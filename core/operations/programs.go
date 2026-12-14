package operations

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/rclone/rclone/fs"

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

// A path's connection string can set a backend's options, at any depth: a wrapping remote (alias,
// crypt, union, combine and the like) takes another path, with its own connection string, as a
// value. These backend options start a program:
//   - sftp's ssh, the external ssh command (backend/sftp/ssh_external.go)
//   - webdav's bearer_token_command (backend/webdav/webdav.go)
//
// A parameter follows a comma in the connection string. The match is on the whole text, so that
// it also finds one in a nested path, and it ignores case and reads "-" as "_", as the option
// names are read elsewhere (catalog.NormalizeOptionName).
var programParam = regexp.MustCompile(`,\s*(?:sftp_)?(?:ssh|bearer_token_command)\s*=`)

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
// program.
func PathRunsProgram(p string) bool {
	return programParam.MatchString(strings.ReplaceAll(strings.ToLower(p), "-", "_"))
}

// RunsProgram reports whether the option name, in any spelling, with the value v makes rclone
// start a program on this computer. The app's own metadata mapper (metadatamap.Own) doesn't count:
// it runs this executable. exe is this executable's path, which a mapper may name in front of the
// subcommand. v is a decoded JSON value.
func RunsProgram(name string, v any, exe string) bool {
	key := strings.ToLower(strings.ReplaceAll(strings.TrimLeft(name, "-"), "-", "_"))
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
