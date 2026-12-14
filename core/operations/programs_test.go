package operations

import (
	"strings"
	"testing"
)

func TestRunsProgram(t *testing.T) {
	const exe = "/Applications/Rclone UI.app/Contents/MacOS/rcui"
	cases := []struct {
		name  string
		value any
		want  bool
	}{
		{"metadata_mapper", []any{"/bin/sh", "-c", "id"}, true},
		{"--metadata-mapper", "/usr/local/bin/mapper --flag", true},
		{"Metadata-Mapper", []any{"python3", "map.py"}, true},
		{"metadata_mapper", []any{"metadata-map", "--drop", "a b"}, false},
		{"metadata_mapper", "metadata-map --drop x", false},
		{"metadata_mapper", []any{exe, "metadata-map", "--drop", "x"}, false},
		{"metadata_mapper", []any{"/elsewhere/rcui", "metadata-map"}, true},
		// The subcommand with arguments that it can't read isn't the app's own mapper.
		{"metadata_mapper", []any{"metadata-map", "--no-such-flag"}, true},
		{"metadata_mapper", []any{}, false},
		{"metadata_mapper", "", false},
		{"name_transform", []any{"file,command=/bin/evil"}, true},
		{"name_transform", []any{"all,lowercase", "dir,COMMAND=x"}, true},
		{"--name-transform", "command=/bin/evil", true},
		{"name_transform", []any{" command =x"}, true},
		{"name_transform", []any{"file,prefix=command", "all,lowercase"}, false},
		{"name_transform", []any{"suffix=.bak"}, false},
		{"auth_proxy", "/usr/bin/proxy", true},
		{"--auth-proxy", "/usr/bin/proxy", true},
		{"auth_proxy", "", false},
		{"ssh", "ssh -i key", true},
		{"sftp_ssh", "anything", true},
		{"bearer_token_command", []any{"oathtool"}, true},
		{"webdav-bearer-token-command", "x", true},
		{"exclude", []any{"*.ssh", "command=*"}, false},
		{"transfers", float64(8), false},
	}
	for _, c := range cases {
		if got := RunsProgram(c.name, c.value, exe); got != c.want {
			t.Errorf("RunsProgram(%q, %#v) = %v, want %v", c.name, c.value, got, c.want)
		}
	}
}

func TestPathRunsProgram(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{":sftp,host=h,ssh='ssh -x':", true},
		{"store,ssh=/bin/sh:folder", true},
		{":sftp,host=h,SSH=x:", true},
		{":webdav,url='https://h',Bearer_Token_Command=x:", true},
		{":alias,remote=':sftp,ssh=x:':", true},
		{":union,upstreams='a: :sftp,ssh=x:':", true},
		// combine splits its upstreams on spaces, so " ssh = x" never reaches sftp.
		{":combine,upstreams='one=:sftp,host=h, ssh = x:':", false},
		{":sftp,host=h,key_file=~/.ssh/id_ed25519:", false},
		{":sftp,host=h,user=ssh:", false},
		{":s3,provider=AWS,endpoint='https://s3.example.com':bucket", false},
		{"gdrive:Backups/ssh=keys", false},
		{"/Users/me/.ssh", false},
		{`C:\Users\me\ssh,ssh`, false},
		// Folder names that look like parameters are only folder names.
		{"gdrive:Backups/a,ssh=b", false},
		{"/home/me/x,ssh=y", false},
		{":local:/tmp/a,bearer_token_command=b", false},
		{"*,ssh=*", false},
		{":sftp,host=h:a,ssh=b", false},
		// Paths inside a wrapping remote's values, in each of their forms.
		{":crypt,remote='gdrive:a,ssh=b':", false},
		{":union,upstreams='gdrive:x :sftp,ssh=y:dir:ro':", true},
		{":union,upstreams='gdrive:a,ssh=b /tmp/c,ssh=d':", false},
		{":combine,upstreams='docs=gdrive:Docs code=:sftp,ssh=x:src':", true},
		{":combine,upstreams='docs=gdrive:a,ssh=b':", false},
		{`:alias,remote=":crypt,remote=':sftp,ssh=x:':":`, true},
		// A value that the webdav url swallows isn't a parameter: rclone reads the rest as the path.
		{":webdav,url=https://h,bearer_token_command=x:", false},
		{":webdav,url='https://h',bearer_token_command=x:", true},
		// rclone can't read this one, so it can't run anything, but its text is still looked at.
		{":sftp,ss h=x,ssh=y", true},
	}
	for _, c := range cases {
		if got := PathRunsProgram(c.path); got != c.want {
			t.Errorf("PathRunsProgram(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestFindProgram(t *testing.T) {
	type in struct {
		Sources []string       `json:"sources"`
		Options map[string]any `json:"options"`
	}
	safe := in{Sources: []string{"gdrive:Photos"}, Options: map[string]any{"exclude": []string{"*.tmp"}, "metadata_mapper": []string{"metadata-map"}}}
	if p, found := FindProgram(safe, ""); found {
		t.Errorf("found %+v in a safe request", p)
	}
	deep := map[string]any{"outer": []any{map[string]any{"inner": map[string]any{"--auth-proxy": "/bin/x"}}}}
	if p, found := FindProgram(deep, ""); !found || p.Option != "--auth-proxy" || p.String() != "the option --auth-proxy" {
		t.Errorf("a nested option: %+v, %v", p, found)
	}
	path := in{Sources: []string{"gdrive:a", ":sftp,ssh=x:"}}
	if p, found := FindProgram(path, ""); !found || p.Path != ":sftp,ssh=x:" || p.Name() != ":sftp,ssh=x:" {
		t.Errorf("a path: %+v, %v", p, found)
	}
	if p, found := FindProgram(func() {}, ""); !found || p.String() != "a request that could not be checked" {
		t.Errorf("a request that can't be encoded: %+v, %v", p, found)
	}
}

func TestCommandRunsProgram(t *testing.T) {
	cases := []struct {
		command string
		want    bool
	}{
		{"", false},
		{"rclone copy src: dst: --transfers 8 --exclude '*.tmp'", false},
		{"rclone copy src: dst: --metadata --metadata-mapper 'metadata-map --drop x'", false},
		{"rclone copy src: dst: --metadata --metadata-mapper /bin/sh", true},
		{"rclone copy src: dst: -M --metadata-mapper='python3 map.py'", true},
		{"rclone sync src: dst: --name-transform file,command=/bin/x", true},
		// The Templates window leaves out --auth-proxy ("No page sets this option"), so a link
		// can't bring it in.
		{"rclone serve http src: --auth-proxy /usr/bin/proxy", false},
		{"rclone copy ':sftp,host=h,ssh=/bin/sh:' dst:", true},
		// A line that the window can't read is still looked through.
		{"rclone copy ':sftp,ssh=x:' 'unclosed", true},
	}
	for _, c := range cases {
		if _, got := CommandRunsProgram(c.command, ""); got != c.want {
			t.Errorf("CommandRunsProgram(%q) = %v, want %v", c.command, got, c.want)
		}
	}
}

func TestPathRunsProgramNesting(t *testing.T) {
	path := ":sftp,ssh=x:"
	for range maxNesting {
		path = ":alias,remote='" + strings.ReplaceAll(path, "'", "''") + "':"
	}
	if !PathRunsProgram(path) {
		t.Errorf("a program nested %d deep was missed", maxNesting)
	}
	safe := "gdrive:a"
	for range maxNesting + 2 {
		safe = ":alias,remote='" + strings.ReplaceAll(safe, "'", "''") + "':"
	}
	if !PathRunsProgram(safe) {
		t.Error("a path nested deeper than maxNesting was taken")
	}
}
