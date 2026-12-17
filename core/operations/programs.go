package operations

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/fspath"

	"github.com/rclone/rclone-ui/core/catalog"
	"github.com/rclone/rclone-ui/core/metadatamap"
)

// Program is something in a request that would make rclone start a program on this computer:
// an option, by the name that the request gives it, or a path whose connection string sets one.
// Both are empty for a request that couldn't be read, and so couldn't be checked.
type Program struct {
	Option string
	Path   string
}

// Name is the option's name or the path, as the request gives it, for a message in any language.
func (p Program) Name() string {
	if p.Option != "" {
		return p.Option
	}
	return p.Path
}

// String describes it in English, for the log and for agents.
func (p Program) String() string {
	switch {
	case p.Option != "":
		return "the option " + p.Option
	case p.Path != "":
		return "the path " + p.Path
	}
	return "a request that could not be checked"
}

// A path's connection string can set a backend's options. These backend options start a program:
//   - sftp's ssh, the external ssh command (backend/sftp/ssh_external.go)
//   - webdav's bearer_token_command (backend/webdav/webdav.go)
var programParams = []string{"ssh", "sftp_ssh", "bearer_token_command", "webdav_bearer_token_command"}

// programParam finds one of programParams in a text that rclone can't read as a path, where
// PathRunsProgram can't tell its parameters from its folders.
var programParam = regexp.MustCompile(`,\s*(?:sftp_)?(?:ssh|bearer_token_command)\s*=`)

// A wrapping remote takes paths as values, and they can wrap others. Deeper than this, a path is
// refused rather than read further.
const maxNesting = 8

// Options that start a program, by their rclone names, other than the metadata mapper and the
// name transform, whose values decide it (RunsProgram). The backend ones are here too, so that
// they are refused under any group, such as Groups.Remotes or a flat flag name.
var programOptions = []string{
	"auth_proxy",                  // a serve's auth proxy (cmd/serve/proxy)
	"ssh",                         // sftp, as a per-remote override
	"sftp_ssh",                    // sftp, as a flag
	"bearer_token_command",        // webdav, as a per-remote override
	"webdav_bearer_token_command", // webdav, as a flag
}

// PathRunsProgram reports whether p's connection string sets a backend option that starts a
// program, at any depth. p is read as rclone reads it (fspath.Parse), so only the connection
// string's parameters count: a folder named "a,ssh=b" is a folder. A wrapping remote (alias,
// crypt, union, combine and the like) takes other paths as its parameters' values, and those are
// read the same way.
func PathRunsProgram(p string) bool {
	parsed, err := fspath.Parse(p)
	if err != nil {
		// rclone can't use such a path either, so a match here refuses only what can't run.
		return programParam.MatchString(normalizeName(p))
	}
	return paramsRunProgram(parsed, 0)
}

// nestedRunsProgram reads a text inside a parameter's value as a path. A text that rclone can't
// read as a path is not one: the wrapping remote doesn't use it as a path either.
func nestedRunsProgram(p string, depth int) bool {
	if depth > maxNesting {
		return true
	}
	parsed, err := fspath.Parse(p)
	return err == nil && paramsRunProgram(parsed, depth)
}

func paramsRunProgram(parsed fspath.Parsed, depth int) bool {
	for key, value := range parsed.Config {
		if slices.Contains(programParams, normalizeName(key)) || valueRunsProgram(value, depth+1) {
			return true
		}
	}
	return false
}

// valueRunsProgram reads a parameter's value as the paths that a wrapping remote may take: one
// path (alias, crypt: remote), a list of them (union: upstreams, each maybe ending in :ro and the
// like), or name=path pairs (combine: upstreams). A value without a colon holds no remote.
func valueRunsProgram(v string, depth int) bool {
	if !strings.Contains(v, ":") {
		return false
	}
	if nestedRunsProgram(v, depth) {
		return true
	}
	var fields fs.SpaceSepList
	if err := fields.Set(v); err != nil {
		fields = strings.Fields(v)
	}
	for _, field := range fields {
		if field != v && nestedRunsProgram(field, depth) {
			return true
		}
		if _, after, ok := strings.Cut(field, "="); ok && nestedRunsProgram(after, depth) {
			return true
		}
	}
	return false
}

// normalizeName reads an option's name as rclone's flags and the catalog do: without leading
// dashes, with "-" as "_", and in any case.
func normalizeName(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimLeft(name, "-"), "-", "_"))
}

// RunsProgram reports whether the option name, in any spelling, with the value v makes rclone
// start a program on this computer. The app's own metadata mapper (metadatamap.Own) doesn't count:
// it runs this executable. exe is this executable's path, which a mapper may name in front of the
// subcommand. v is a decoded JSON value.
func RunsProgram(name string, v any, exe string) bool {
	key := normalizeName(name)
	switch {
	case key == "metadata_mapper":
		argv := textList(v)
		if len(argv) == 0 {
			return false
		}
		_, own := metadatamap.Own(argv, exe)
		return !own
	case key == "name_transform":
		return slices.ContainsFunc(textList(v), transformRunsCommand)
	case slices.Contains(programOptions, key):
		return !isBlank(v)
	}
	return false
}

// transformRunsCommand reports whether a name transform uses the command conversion, which runs
// a program for each name (lib/transform). rclone reads `[file,|dir,|all,]key[=value]` and matches
// the key without regard to case. A comma-separated list is read the same way, item by item.
func transformRunsCommand(t string) bool {
	for _, part := range strings.Split(t, ",") {
		key, _, _ := strings.Cut(part, "=")
		if strings.EqualFold(strings.TrimSpace(key), "command") {
			return true
		}
	}
	return false
}

// textList reads an option's value as rclone reads a list: a JSON list of texts, or one text
// that rclone splits on spaces, with quotes (fs.SpaceSepList).
func textList(v any) []string {
	switch v := v.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		var list fs.SpaceSepList
		if err := list.Set(v); err != nil {
			return strings.Fields(v)
		}
		return list
	}
	return nil
}

// FindProgram looks through a request for anything that would make rclone start a program on
// this computer: an option that RunsProgram reports, under any key of any object at any depth,
// or a text that PathRunsProgram reports. request is any value that encodes as JSON, such as a
// tool's input or a parsed command. It returns the first one found.
func FindProgram(request any, exe string) (Program, bool) {
	b, err := json.Marshal(request)
	if err != nil {
		// Something that can't be read can't be checked, so it is refused.
		return Program{}, true
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return Program{}, true
	}
	return findProgram(v, exe)
}

// CommandRunsProgram checks an rclone command line, as the Templates window reads it
// (catalog.ParseCommand), and also its text, for a path whose connection string runs a program.
// An add-template link carries such a line, and a link can come from any web page.
func CommandRunsProgram(command, exe string) (Program, bool) {
	if strings.TrimSpace(command) == "" {
		return Program{}, false
	}
	if parsed, err := catalog.New(exe).ParseCommand(command); err == nil {
		if p, found := FindProgram(parsed, exe); found {
			return p, true
		}
	}
	return FindProgram(command, exe)
}

func findProgram(v any, exe string) (Program, bool) {
	switch v := v.(type) {
	case map[string]any:
		for _, key := range sortedKeys(v) {
			if RunsProgram(key, v[key], exe) {
				return Program{Option: key}, true
			}
			if PathRunsProgram(key) {
				return Program{Path: key}, true
			}
			if found, ok := findProgram(v[key], exe); ok {
				return found, true
			}
		}
	case []any:
		for _, e := range v {
			if found, ok := findProgram(e, exe); ok {
				return found, true
			}
		}
	case string:
		if PathRunsProgram(v) {
			return Program{Path: v}, true
		}
	}
	return Program{}, false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
