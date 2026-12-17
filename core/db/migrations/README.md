# Schema

These files make `app.db` and change it from one release to the next. They run in name order. At
each start, a database runs the files that it hasn't run yet, so a new database runs all of them.

| Number | Owner | What |
|---|---|---|
| 0001 | core/db | the base (app metadata) |
| 0002 | core/settings, core/prefs | settings, prefs |
| 0003 | core/templates, core/favorites | templates, favourites |
| 0004 | core/config, core/remotes | the config's password command, each remote's cached fsinfo |
| 0005 | core/transfers | transfers, their files |
| 0006 | core/notifications | targets, SMTP |
| 0007 | core/mounts, core/serves, core/children | automounts, stopped mounts |
| 0101 | core/launcher | the launcher's usage history |
| 0103 | core/watchers | watchers |
| 0104 | core/schedules | schedules |

A file is named `NNNN_<what>.sql` (lower case, digits and `_`).

## Changing the schema

A file that is in a release, a beta's too, can't change. To change the schema, add a file with the
next number after the last one (`0105_…`, then `0106_…`), whatever its owner is. A file numbered
before a released file has the same effect as an edit.

Until a file is released, you can edit it. Then delete your dev data folder, which ran the old
version.

The files that a database hasn't run all run in one transaction, so either all of them apply or
none does. So a file can't use `BEGIN`, `COMMIT` or `VACUUM`. Foreign keys are on, and a
transaction can't turn them off. So `DROP TABLE` on a table that others reference runs their
`ON DELETE` actions, and rebuilding such a table needs a change to how the files run.

## How a database knows what it ran

A database keeps a hash of the files that it ran in `meta.schema` (`core/db/schema.go`). The hash
covers each file's name and its SQL, without comments and with runs of whitespace collapsed, so an
edit to a comment doesn't change it.

At start, the app looks for the file whose hash (with the files before it) matches, and runs the
files after it. If no file matches, a newer version or another app made the database, or a file
that it ran was edited since. The app refuses the database and leaves it unchanged.

## Tests

- A change to the schema changes the golden: run `go test ./core/db -update` and commit
  `core/db/testdata/schema/app.sql` with the change.
- `core/db/testdata/released` has a dump of a new database from each release that changed the
  schema. The tests open each one with this build, and compare its schema with a new database's.
  After such a release, make a new database with the release's code (in a worktree of its tag,
  open one with `db.Open` from a small `main`), and add its dump:
  `sqlite3 app.db .dump > core/db/testdata/released/X.Y.Z.sql`.
