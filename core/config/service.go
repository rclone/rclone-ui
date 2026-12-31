package config

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/fs"

	"github.com/rclone/rclone-ui/core/bus"
	"github.com/rclone/rclone-ui/core/db"
	"github.com/rclone/rclone-ui/core/errs"
	"github.com/rclone/rclone-ui/core/i18n"
	"github.com/rclone/rclone-ui/core/internal/atomicfile"
	"github.com/rclone/rclone-ui/core/internal/hostenv"
	"github.com/rclone/rclone-ui/core/keychain"
	"github.com/rclone/rclone-ui/core/logs"
	"github.com/rclone/rclone-ui/core/rclone"
)

var (
	ErrWrongPassword   = rclone.ErrWrongPassword
	ErrNeedsPassword   = errs.Precondition("the config is encrypted: enter its password")
	errPasswordChanged = errs.Precondition("The config file's password was changed outside the app, so your changes were not saved. Unlock the config with its new password, then save again.")
)

type Secrets interface {
	Get(account string) (string, error)
	Set(account, secret string) error
	Delete(account string) error
}

var defaultPath = rclone.DefaultConfigPath

type Service struct {
	db      *db.DB
	bus     *bus.Bus
	secrets Secrets

	op sync.Mutex

	mu       sync.Mutex
	path     string
	store    *rclone.Store
	inUse    func() []i18n.Text
	unlocked []func()
	password string
	unsaved  string
}

type Options struct {
	DB      *db.DB
	Path    string
	Bus     *bus.Bus
	Secrets Secrets
	// InUse names the children (mounts, serves, the tunnel) that run on the file. While any run,
	// its password can't be changed. It is called during a password change, so it must not call
	// the service. nil means none.
	InUse func() []i18n.Text
}

func New(o Options) *Service {
	return &Service{db: o.DB, bus: o.Bus, secrets: o.Secrets, inUse: o.InUse, path: o.Path}
}

// OnUnlocked adds fn to the functions called after Unlock opens the locked file.
func (s *Service) OnUnlocked(fn func()) {
	s.mu.Lock()
	s.unlocked = append(s.unlocked, fn)
	s.mu.Unlock()
}

// Prepare runs before rclone's init. It returns the file's path and its password, or "" when no
// password is known.
func (s *Service) Prepare(ctx context.Context) (path, password string) {
	return s.Path(), s.knownPassword(ctx)
}

// Attach gives the service rclone's store, once rclone's init has opened the file.
func (s *Service) Attach(store *rclone.Store) {
	s.mu.Lock()
	s.store = store
	s.mu.Unlock()
}

// Locked reports whether the file is encrypted and still waits for its password.
func (s *Service) Locked() bool {
	s.mu.Lock()
	store := s.store
	s.mu.Unlock()
	return store != nil && store.State().Status == rclone.StatusNeedsPassword
}

func (s *Service) Path() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

func (s *Service) passwordCommand(ctx context.Context) (string, error) {
	var command string
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT password_command FROM config WHERE id = 1`).Scan(&command)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return command, err
}

func (s *Service) knownPassword(ctx context.Context) string {
	s.mu.Lock()
	path, pw := s.path, s.password
	s.mu.Unlock()
	if pw != "" || !rclone.IsEncrypted(path) {
		return pw
	}
	if v, err := s.secrets.Get(keychain.ConfigAccount(path)); err == nil && v != "" && rclone.CheckPassword(path, v) == nil {
		pw = v
	} else if command, err := s.passwordCommand(ctx); err == nil && command != "" {
		if v, err := runPasswordCommand(ctx, command); err == nil && rclone.CheckPassword(path, v) == nil {
			pw = v
		}
	}
	if pw != "" {
		s.mu.Lock()
		s.password = pw
		s.mu.Unlock()
	}
	return pw
}

func runPasswordCommand(ctx context.Context, command string) (string, error) {
	var args fs.SpaceSepList
	if err := args.Set(command); err != nil || len(args) == 0 {
		return "", fmt.Errorf("the password command %q can't be read", command)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := hostenv.Command(ctx, args[0], args[1:]...).Output()
	if err != nil {
		return "", fmt.Errorf("the password command failed: %w", err)
	}
	pw := strings.Trim(string(out), "\r\n")
	if pw == "" {
		return "", errors.New("the password command returned nothing")
	}
	return pw, nil
}

func passwordSavePromptKey(path string) string {
	return fmt.Sprintf("config.skipPasswordSavePrompt.%x", sha256.Sum256([]byte(filepath.Clean(path))))
}

func (s *Service) SkipPasswordSavePrompt(ctx context.Context) error {
	key := passwordSavePromptKey(s.Path())
	return s.db.Write(ctx, func(tx *sql.Tx) error { return db.SetMeta(ctx, tx, key, "true") })
}

func (s *Service) Get(ctx context.Context) (*ConfigFile, error) {
	command, err := s.passwordCommand(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	path, store, unsaved := s.path, s.store, s.unsaved
	s.mu.Unlock()
	c := &ConfigFile{Path: path, PasswordCommand: command}
	describeFile(c, store)
	if unsaved != "" && c.SaveError == "" {
		c.setSaveError(i18n.Saved(unsaved))
	}
	// The keychain is checked last, and only for an encrypted file, because a keychain may ask
	// the user each time. The result isn't cached, because the account can be changed in
	// Keychain Access at any time.
	if c.Encrypted {
		key := passwordSavePromptKey(path)
		value, _, err := s.db.GetMeta(ctx, key)
		if err != nil {
			return nil, err
		}
		c.SkipPasswordSavePrompt = value == "true"
		if v, err := s.secrets.Get(keychain.ConfigAccount(path)); err == nil && v != "" {
			c.PasswordSaved = true
		}
	}
	return c, nil
}

func describeFile(c *ConfigFile, store *rclone.Store) {
	if store == nil || !SameFile(store.Path(), c.Path) {
		if _, err := os.Stat(c.Path); errors.Is(err, os.ErrNotExist) {
			c.Status = StatusMissing
			return
		} else if err != nil {
			c.Status = StatusError
			c.setMessage(i18n.Saved(i18n.Save(err)))
			return
		}
		c.Encrypted = rclone.IsEncrypted(c.Path)
		c.Status = StatusOK
		return
	}
	st := store.State()
	c.Encrypted = st.Encrypted
	c.setMessage(i18n.Saved(st.Message))
	if st.SaveError != "" {
		// i18n: Why rclone's last save of the config file failed.
		c.setSaveError(i18n.M("not saved: %s", i18n.Saved(st.SaveError)))
	}
	switch st.Status {
	case rclone.StatusOK:
		c.Status = StatusOK
	case rclone.StatusNeedsPassword:
		c.Status = StatusNeedsPassword
	default:
		c.Status = StatusError
	}
	if _, err := os.Stat(c.Path); errors.Is(err, os.ErrNotExist) && c.Status == StatusOK {
		c.Status = StatusMissing
	}
}

// SameFile reports whether a and b refer to the same file. That is the case when the cleaned
// paths are equal, or when both paths lead to the same existing file (through a link or a
// different spelling).
func SameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

func writeAtomic(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	return atomicfile.WriteFile(path, data, mode)
}

func (s *Service) changed() { s.bus.Publish(bus.ConfigChanged, nil) }

// SetPasswordCommand sets the command that gives the file's password, or removes it when
// command is "".
func (s *Service) SetPasswordCommand(ctx context.Context, command string) (*ConfigFile, error) {
	command = strings.TrimSpace(command)
	if command != "" {
		var args fs.SpaceSepList
		if err := args.Set(command); err != nil || len(args) == 0 {
			return nil, errs.Field("passwordCommand", "That command can't be read.")
		}
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO config (id, password_command) VALUES (1, ?)
			ON CONFLICT (id) DO UPDATE SET password_command = excluded.password_command`, command)
		return err
	}); err != nil {
		return nil, err
	}
	s.changed()
	return s.Get(ctx)
}

func (s *Service) rememberPassword(path, password string, keep bool, unsaved func(err error) i18n.Text) {
	var why string
	if keep {
		if err := s.secrets.Set(keychain.ConfigAccount(path), password); err != nil {
			logs.Logger(logs.CompConfig, "").Error("saving the config's password to the keychain", "path", path, "error", err)
			why = i18n.SaveText(unsaved(err))
		}
	}
	s.mu.Lock()
	s.password = password
	s.unsaved = why
	s.mu.Unlock()
}

// ForgetPassword takes the file's password out of the keychain. The password is still kept for
// this run, because the open file and its children still need it.
func (s *Service) ForgetPassword(ctx context.Context) (*ConfigFile, error) {
	_ = s.secrets.Delete(keychain.ConfigAccount(s.Path()))
	s.mu.Lock()
	s.unsaved = ""
	s.mu.Unlock()
	s.changed()
	return s.Get(ctx)
}

// Unlock opens the file with password. When the file is already open, it only remembers the
// password.
func (s *Service) Unlock(ctx context.Context, password string, remember bool) (*ConfigFile, error) {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	path, store := s.path, s.store
	s.mu.Unlock()
	if err := rclone.CheckPassword(path, password); err != nil {
		return nil, err
	}
	s.rememberPassword(path, password, remember, func(err error) i18n.Text {
		// i18n: The value is the keychain's error.
		return i18n.M("Unlocked, but the password couldn't be saved to the keychain: %s", err)
	})
	if store.State().Status == rclone.StatusOK && SameFile(store.Path(), path) {
		s.changed()
		return s.Get(ctx)
	}
	if err := store.Open(path, password); err != nil {
		return nil, err
	}
	s.mu.Lock()
	fns := s.unlocked
	s.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	s.changed()
	return s.Get(ctx)
}

// SetPassword encrypts the file with password, or changes its password. The encrypted file is
// written first, and then rclone opens it with the new key, as Unlock does. If the write fails,
// the file, rclone's key and the saved password stay as they were. The same is true when rclone
// saves the file between those two steps (see rekeyRaced). The change is refused while a child
// runs on the file. The child keeps the key it started with, so its next save (after a token
// refresh, for example) would write the file under the old key again, or in plain text.
func (s *Service) SetPassword(ctx context.Context, password string, remember bool) (*ConfigFile, error) {
	s.op.Lock()
	defer s.op.Unlock()
	path, store, err := s.rekeyable(ctx)
	if err != nil {
		return nil, err
	}
	old := s.runPassword()
	plain, err := store.Serialize()
	if err != nil {
		return nil, err
	}
	data, err := rclone.EncryptConfig([]byte(plain), password)
	if err != nil {
		return nil, err
	}
	if err := rekeyWrite(path, data); err != nil {
		// i18n: The value is the error of the file's write, often the system's, in English.
		return nil, errs.Said(errs.CodeFailed, i18n.M("the config wasn't saved, and its password is unchanged: %s", err))
	}
	if err := store.Open(path, password); err != nil {
		return nil, err
	}
	if st := store.State(); st.Status != rclone.StatusOK || !st.Encrypted {
		return nil, rekeyRaced(store, path, old)
	}
	_ = s.secrets.Delete(keychain.ConfigAccount(path))
	s.rememberPassword(path, password, remember, func(err error) i18n.Text {
		// i18n: The value is the keychain's error.
		return i18n.M("The password was set, but the password couldn't be saved to the keychain: %s", err)
	})
	s.changed()
	return s.Get(ctx)
}

// RemovePassword saves the file unencrypted. It is refused in the same cases as SetPassword. The
// plain file is written first. The password is removed from this run and from the keychain only
// after rclone has opened the file without one.
func (s *Service) RemovePassword(ctx context.Context) (*ConfigFile, error) {
	s.op.Lock()
	defer s.op.Unlock()
	path, store, err := s.rekeyable(ctx)
	if err != nil {
		return nil, err
	}
	old := s.runPassword()
	plain, err := store.Serialize()
	if err != nil {
		return nil, err
	}
	if err := rekeyWrite(path, []byte(plain)); err != nil {
		// i18n: The value is the error of the file's write, often the system's, in English.
		return nil, errs.Said(errs.CodeFailed, i18n.M("the config wasn't saved, and its password is unchanged: %s", err))
	}
	if err := store.Open(path, ""); err != nil {
		return nil, err
	}
	if st := store.State(); st.Status != rclone.StatusOK || st.Encrypted {
		return nil, rekeyRaced(store, path, old)
	}
	s.mu.Lock()
	s.password, s.unsaved = "", ""
	s.mu.Unlock()
	_ = s.secrets.Delete(keychain.ConfigAccount(path))
	s.changed()
	return s.Get(ctx)
}

// StateChanged is called when the file's state changes (rclone.Store's OnState). Suppose rclone
// has the file open, in plain text, with no key held, while this run knows a password for it.
// Then its password was removed outside the app, and the store dropped its key when it reloaded
// the file. In that case the password is removed from this run and from the keychain, as
// RemovePassword does. A file that was emptied keeps its key, so its password is kept too.
func (s *Service) StateChanged(st rclone.State) {
	if st.Status != rclone.StatusOK || st.Encrypted || st.Keyed {
		return
	}
	s.mu.Lock()
	path, known := s.path, s.password != ""
	if known && SameFile(path, st.Path) {
		s.password, s.unsaved = "", ""
	} else {
		known = false
	}
	s.mu.Unlock()
	if known {
		_ = s.secrets.Delete(keychain.ConfigAccount(path))
	}
}

var rekeyWrite = writeAtomic

var errRekeyRaced = errs.Said(errs.CodeFailed, i18n.M("the config was saved with an old password while the password changed (a sign-in refreshing), so its password is unchanged: try again"))

func rekeyRaced(store *rclone.Store, path, old string) error {
	if err := store.Open(path, old); err != nil {
		return fmt.Errorf("%w (reopening it: %w)", errRekeyRaced, err)
	}
	return errRekeyRaced
}

func (s *Service) runPassword() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.password
}

func (s *Service) rekeyable(ctx context.Context) (string, *rclone.Store, error) {
	c, err := s.Get(ctx)
	if err != nil {
		return "", nil, err
	}
	switch c.Status {
	case StatusNeedsPassword:
		return "", nil, ErrNeedsPassword
	case StatusError:
		// i18n: The value is the reason, often in rclone's words.
		return "", nil, errs.Errorf("The config file can't be read, so its password can't change: %s", c.message)
	}
	s.mu.Lock()
	store := s.store
	s.mu.Unlock()
	if s.inUse != nil {
		if what := s.inUse(); len(what) > 0 {
			// i18n: The value lists the mounts, serves and other things that use the config file.
			return "", nil, errs.Errorf("Stop these first. They use this config and would undo the change: %s", list(what))
		}
	}
	return c.Path, store, nil
}

// ReadText returns the file's text, decrypted with the password the app knows for it.
func (s *Service) ReadText(ctx context.Context) (string, error) {
	path := s.Path()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !rclone.IsEncrypted(path) {
		return string(data), nil
	}
	pw := s.knownPassword(ctx)
	if pw == "" {
		return "", ErrNeedsPassword
	}
	plain, err := rclone.DecryptConfig(data, pw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// WriteText replaces the file's text atomically, once CheckText accepts it. If the file is
// encrypted, the new text is encrypted with its password. The check runs under s.op, so it sees
// the file's current state. rclone reads the file again through the watcher.
//
// A password that no longer opens the file was changed outside the app. Writing with it would
// undo that change, so nothing is written, and this run forgets it (errPasswordChanged).
func (s *Service) WriteText(ctx context.Context, text string) error {
	if err := CheckText(text); err != nil {
		return err
	}
	s.op.Lock()
	defer s.op.Unlock()
	path := s.Path()
	data := []byte(text)
	if rclone.IsEncrypted(path) {
		pw := s.knownPassword(ctx)
		if pw == "" {
			return ErrNeedsPassword
		}
		if rclone.CheckPassword(path, pw) != nil {
			s.mu.Lock()
			if s.password == pw {
				s.password = ""
			}
			s.mu.Unlock()
			return errPasswordChanged
		}
		var err error
		if data, err = rclone.EncryptConfig(data, pw); err != nil {
			return err
		}
	}
	if err := writeAtomic(path, data); err != nil {
		return err
	}
	s.mu.Lock()
	store := s.store
	s.mu.Unlock()
	if store != nil && SameFile(store.Path(), path) {
		store.Poll()
	}
	return nil
}

// Export copies the file, as it is on disk, to path. path can't be the file itself, because the
// copy would start by emptying it.
func (s *Service) Export(ctx context.Context, path string) error {
	s.op.Lock()
	defer s.op.Unlock()
	own := s.Path()
	if SameFile(own, path) {
		return errs.Field("path", "That's the config file itself. Choose another file.")
	}
	data, err := os.ReadFile(own)
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(path, data, 0o600)
}

// ChildPassword returns the password that a child rclone (a mount, a serve, the tunnel) needs
// for the file. It returns "" for a plain file, and ErrNeedsPassword when the file is encrypted
// and no password is known. The supervisor passes it to the child in a one-time key file, never
// in the environment or the arguments.
func (s *Service) ChildPassword(ctx context.Context) (string, error) {
	if !rclone.IsEncrypted(s.Path()) {
		return "", nil
	}
	if pw := s.knownPassword(ctx); pw != "" {
		return pw, nil
	}
	return "", ErrNeedsPassword
}

func list(items []i18n.Text) i18n.Text {
	if len(items) == 0 {
		return i18n.Text{}
	}
	out := items[0]
	for _, it := range items[1:] {
		// i18n: Joins two items of a list, as in "Mount gdrive: at /mnt, Serve photos: over HTTP".
		out = i18n.M("%s, %s", out, it)
	}
	return out
}
