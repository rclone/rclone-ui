package remotes

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"

	"github.com/rclone/rclone-ui/core/bus"
)

type quotaFs struct {
	fs.Fs
	usage    fs.Usage
	features *fs.Features
}

func (f *quotaFs) Features() *fs.Features { return f.features }

func (f *quotaFs) About(context.Context) (*fs.Usage, error) {
	u := f.usage
	return &u, nil
}

func init() {
	fs.Register(&fs.RegInfo{
		Name: "quota", Description: "a memory remote that reports the quota in its config (tests)",
		NewFs: func(ctx context.Context, name, root string, m configmap.Mapper) (fs.Fs, error) {
			mem, err := fs.Find("memory")
			if err != nil {
				return nil, err
			}
			f, err := mem.NewFs(ctx, name, root, m)
			if err != nil {
				return nil, err
			}
			q := &quotaFs{Fs: f}
			for key, field := range map[string]**int64{"total": &q.usage.Total, "used": &q.usage.Used, "other": &q.usage.Other, "free": &q.usage.Free} {
				if v, ok := m.Get(key); ok {
					n, err := strconv.ParseInt(v, 10, 64)
					if err != nil {
						return nil, err
					}
					*field = &n
				}
			}
			q.features = (&fs.Features{}).Fill(ctx, q)
			return q, nil
		},
	})
}

func TestHealthQuota(t *testing.T) {
	remotes := map[string]struct {
		quota      string
		used, free int64
	}{
		// Dropbox and Mega subtract unsigned numbers, and rclone caps the result at the int64 maximum.
		"dropbox": {"total = 200\nused = 400\nfree = 9223372036854775807", 400, 0},
		"box":     {"total = 200\nused = 400\nfree = -200", 400, 0},
		// Google Drive reports Gmail and Photos as other usage, which takes space from the same quota.
		"drive":     {"total = 150\nused = 30\nother = 100\nfree = 20", 130, 20},
		"drivefull": {"total = 150\nused = 30\nother = 130\nfree = -10", 160, 0},
		// A local disk keeps some space for root, so its free space is less than total - used.
		"local": {"total = 100\nused = 40\nfree = 50", 40, 50},
	}
	var config strings.Builder
	for name, r := range remotes {
		fmt.Fprintf(&config, "[%s]\ntype = quota\n%s\n\n", name, r.quota)
	}
	s, sub := setup(t, config.String())
	s.Health(context.Background())
	for checked := map[string]bool{}; len(checked) < len(remotes); {
		checked[waitEvent(t, sub, bus.RemotesHealth).Data.(bus.RemotesHealthData).ID] = true
	}
	health := s.Health(context.Background())
	for name, want := range remotes {
		q := health[name].About
		if q == nil || q.Used == nil || q.Free == nil {
			t.Errorf("%s: %+v", name, health[name])
			continue
		}
		if *q.Used != want.used || *q.Free != want.free {
			t.Errorf("%s: used %d, free %d, want %d, %d", name, *q.Used, *q.Free, want.used, want.free)
		}
	}
}
