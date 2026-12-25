package core

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/rclone/rclone/lib/atexit"

	"github.com/rclone/rclone-ui/core/browse"
	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/children"
	"github.com/rclone/rclone-ui/core/config"
	"github.com/rclone/rclone-ui/core/datadir"
	"github.com/rclone/rclone-ui/core/db"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/favorites"
	"github.com/rclone/rclone-ui/core/files"
	"github.com/rclone/rclone-ui/core/internal/hostenv"
	"github.com/rclone/rclone-ui/core/keychain"
	"github.com/rclone/rclone-ui/core/launcher"
	"github.com/rclone/rclone-ui/core/linkresolve"
	"github.com/rclone/rclone-ui/core/logs"
	"github.com/rclone/rclone-ui/core/logs/rclonelog"
	"github.com/rclone/rclone-ui/core/media"
	"github.com/rclone/rclone-ui/core/mounts"
	"github.com/rclone/rclone-ui/core/notifications"
	"github.com/rclone/rclone-ui/core/prefs"
	"github.com/rclone/rclone-ui/core/rclone"
	"github.com/rclone/rclone-ui/core/remotes"
	"github.com/rclone/rclone-ui/core/schedules"
	"github.com/rclone/rclone-ui/core/serves"
	"github.com/rclone/rclone-ui/core/settings"
	"github.com/rclone/rclone-ui/core/telemetry"
	"github.com/rclone/rclone-ui/core/templates"
	"github.com/rclone/rclone-ui/core/transfers"
	"github.com/rclone/rclone-ui/core/tunnel"
	"github.com/rclone/rclone-ui/core/vfs"
	"github.com/rclone/rclone-ui/core/watchers"
)

const startWait = 10 * time.Second

const runningFile = "running"

type Options struct {
	// DataDir is the app's data folder. "" means the OS's default app data folder.
	DataDir string
	// RunDir is the folder for the children's sockets ($APP_RUN_DIR). It is useful when the temp
	// folder's path would make a socket path too long. "" means datadir.SocketDir's default.
	RunDir string
	// LogLevel is rclone's log level. "" means the level from the settings.
	LogLevel string
	// Log is the app's log, which the core and rclone write to. The ui opens and closes it.
	Log *logs.Log
	// HostEnv is the environment for the programs that the core starts. nil means this process's
	// environment.
	HostEnv []string
	// APIs are the APIs that the shell binds. Start connects them to their services once the
	// services start, and fails them when the core can't start. They are created with the same
	// data folder and log (APIOptions).
	APIs *APIs
}

type Core struct {
	opts      Options
	exe       string
	dataDir   string
	runDir    string
	socketDir string
	unclean   bool
	crashed   bool

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	stopping bool
	goes     sync.WaitGroup
	down     sync.Once
	backoff  children.Backoff

	release func()
	db      *db.DB
	bus     *bus.Bus
	logs    *logs.Log

	// configPath is the open config file. configDB and cacheDir hold its data: the data folder's
	// for rclone's default file, its folder in datadir.ConfigsDir for any other file.
	configPath string
	configDB   *db.DB
	cacheDir   string

	built bool

	keychain      *keychain.Keychain
	telemetry     *telemetry.Service
	settings      *settings.Service
	prefs         *prefs.Service
	templates     *templates.Service
	favorites     *favorites.Service
	launcher      *launcher.Service
	store         *rclone.Store
	configs       *config.Service
	remotes       *remotes.Service
	lister        *browse.Lister
	files         *files.Service
	media         *media.Signer
	notifications *notifications.Service
	children      *children.Supervisor
	mounts        *mounts.Service
	serves        *serves.Service
	vfs           *vfs.Service
	transfers     *transfers.Service
	watchers      *watchers.Service
	schedules     *schedules.Service
	links         *linkresolve.Resolver
	tunnel        *tunnel.Service

	libraryPath string
}

// Start boots the core and connects opts.APIs to their services. On an error, it stops whatever
// had started. The process-wide state that rclone set up remains, so a retry needs a new process.
func Start(opts Options) (*Core, error) {
	// This must run before anything registers with rclone's lib/atexit. The first registration
	// would otherwise install a signal handler that exits the process without going through the
	// UI's quit flow.
	atexit.IgnoreSignals()
	hostenv.Set(opts.HostEnv)
	c := &Core{opts: opts, exe: executable()}
	c.libraryPath = children.AppImageLibraryPath()
	c.ctx, c.cancel = context.WithCancel(context.Background())
	if err := c.boot(c.ctx); err != nil {
		c.Shutdown(context.Background(), false)
		opts.APIs.fail(err)
		return nil, err
	}
	opts.APIs.set(c)
	return c, nil
}

func (c *Core) DataDir() string { return c.dataDir }

// Crashed reports whether the last run appears to have crashed and how many transfers
// it left unfinished. A logout can interrupt transfers without a crash.
func (c *Core) Crashed() (crashed bool, interrupted int) {
	if !c.unclean {
		return false, 0
	}
	return c.crashed, c.transfers.Interrupted()
}

func executable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

func (c *Core) boot(ctx context.Context) error {
	dir := c.opts.DataDir
	if dir == "" {
		d, err := datadir.Default()
		if err != nil {
			return err
		}
		dir = d
	}
	c.dataDir = dir
	release, err := datadir.Lock(ctx, dir, startWait)
	if err != nil {
		return err
	}
	c.release = release
	if c.runDir, err = datadir.RunDir(dir, ""); err != nil {
		return fmt.Errorf("run directory: %w", err)
	}
	if c.socketDir, err = datadir.SocketDir(dir, c.opts.RunDir); err != nil {
		return fmt.Errorf("the children's sockets' folder (set another with APP_RUN_DIR): %w", err)
	}

	c.logs = c.opts.Log
	if c.logs == nil {
		if c.logs, err = logs.Open(logs.Options{Path: filepath.Join(dir, datadir.LogsDir, "rcui.log")}); err != nil {
			return err
		}
	}
	slog.SetDefault(slog.New(c.logs.Handler()))
	rclonelog.Install(c.logs)
	c.unclean, c.crashed = markRunning(filepath.Join(c.runDir, runningFile), c.crashLogPath())

	if c.db, err = db.Open(ctx, filepath.Join(dir, datadir.AppDB)); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	c.Go("db.maintain", c.db.Maintain)
	if err := c.openConfigData(ctx); err != nil {
		return err
	}

	c.bus = bus.New()
	return c.startServices(ctx)
}

// configFileKey is the meta key that holds the config file that the app opens: a name from
// config.Files, or "" for rclone's default file.
const configFileKey = "config.file"

// openConfigData opens the chosen config file's data. A chosen file that is gone gives way to
// rclone's default file.
func (c *Core) openConfigData(ctx context.Context) error {
	def, err := rclone.DefaultConfigPath()
	if err != nil {
		return err
	}
	c.configPath = def
	name, _, err := c.db.GetMeta(ctx, configFileKey)
	if err != nil {
		return err
	}
	if name != "" {
		path := filepath.Join(filepath.Dir(def), name)
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			c.configPath = path
		} else {
			logs.Logger(logs.CompConfig, "").WarnContext(ctx, "the chosen config file can't be opened; opening rclone's default file", "path", path, "error", err)
		}
	}
	dir := c.dataDir
	c.configDB = c.db
	if filepath.Clean(c.configPath) != filepath.Clean(def) {
		dir = filepath.Join(c.dataDir, datadir.ConfigsDir, filepath.Base(c.configPath))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("the config's data folder: %w", err)
		}
		if c.configDB, err = db.Open(ctx, filepath.Join(dir, datadir.AppDB)); err != nil {
			return fmt.Errorf("the config's database: %w", err)
		}
		c.Go("config.db.maintain", c.configDB.Maintain)
	}
	c.cacheDir = filepath.Join(dir, datadir.CacheDir)
	return nil
}

// ChooseConfigFile makes name, a file from config.Files, the config file that the app opens from
// its next start. It reports false when name is open already.
func (c *Core) ChooseConfigFile(ctx context.Context, name string) (bool, error) {
	files, err := c.configs.Files()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(files, func(f config.FileChoice) bool { return f.Name == name })
	if i < 0 {
		return false, errs.NotFound("config file", "‘%s’ isn't in rclone's config folder anymore.", name)
	}
	if files[i].Open {
		return false, nil
	}
	if files[i].IsDefault {
		name = ""
	}
	return true, c.db.Write(ctx, func(tx *sql.Tx) error { return db.SetMeta(ctx, tx, configFileKey, name) })
}

func (c *Core) crashLogPath() string {
	return filepath.Join(filepath.Dir(c.logs.Path()), "crash.log")
}

// A leftover file always prevents schedules from resuming automatically. Linux can
// end the session before Shutdown removes it, so only report a crash from an earlier
// session if the runtime wrote a crash log during that run.
func markRunning(path, crashLog string) (unclean, crashed bool) {
	previous, statErr := os.Stat(path)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		logs.Logger(logs.CompApp, logs.SubStartup).Warn("writing the running file; a crash won't be noticed at the next start", "error", err)
	}
	if statErr != nil {
		return false, false
	}
	if !previousSession(previous.ModTime()) {
		return true, true
	}
	trace, err := os.Stat(crashLog)
	return true, err == nil && trace.Size() > 0 && !trace.ModTime().Before(previous.ModTime())
}
