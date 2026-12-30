# sqlite

A SQLite driver for Alloy, over the C library. It is a dependency, not
part of the standard library: it calls C through `ffi`, so it lives in its
own module and needs a system SQLite.

The shape follows [pgx](https://github.com/jackc/pgx) — `Open`, `Exec`,
`Query`, `QueryRow`, parameters kept apart from the SQL text — in Alloy's
own idiom: `Result` instead of error returns, and typed row getters
(`row.Int(0)`, `row.Text(1)`) instead of `Scan` into pointers, since Alloy
has no pointers to hand values to.

## Use

Install the SQLite development files on the machine that builds your
program (the library alone is enough for a prebuilt binary):

- macOS: `brew install sqlite`
- Debian/Ubuntu: `sudo apt-get install libsqlite3-dev`

Then add the module to your program. In the directory of its `alloy.mod`
(`alloyc mod init example.com/you/app` writes one):

```sh
alloyc get github.com/anicoll/alloy/drivers/sqlite
```

The driver calls C, so `alloyc get` asks you to add this line to
`alloy.mod` yourself:

```
allow-c github.com/anicoll/alloy/drivers/sqlite
```

To build against a clone of the repository instead, without `alloyc get`,
write these three lines in `alloy.mod`, with the path of your clone. The
version is not read, but the `require` line has to be there:

```
require github.com/anicoll/alloy/drivers/sqlite v0.0.0
replace github.com/anicoll/alloy/drivers/sqlite => ../alloy/drivers/sqlite
allow-c github.com/anicoll/alloy/drivers/sqlite
```

`link sqlite3` is in this module's `alloy.mod`. On macOS, if the linker
does not find Homebrew's libraries, set `LIBRARY_PATH` to
`/opt/homebrew/lib`.

```alloy
package main

import (
	"fmt"
	"github.com/anicoll/alloy/drivers/sqlite"
)

func main() Result[void] {
	db := sqlite.Open("app.db")?
	_ = db.Exec("create table if not exists t (n integer, name text)")?
	_ = db.Exec("insert into t values (?, ?)", sqlite.Value.Int(1), sqlite.Value.Text("Ann"))?
	row := db.QueryRow("select name from t where n = ?", sqlite.Value.Int(1))?
	fmt.Println(row.Text(0)?)
	return Ok()
}
```

## API

- `Open(name)` opens a database, creating it if needed; `":memory:"` is
  one that lives only in the program.
- `Exec(sql, params...)` runs one statement and reports how many rows an
  insert, update or delete changed, not counting what triggers and
  foreign key actions changed. `Query(sql, params...)` reads all of the rows, buffered, so
  the database is free for the next query as soon as it returns.
  `QueryRow` takes the first row, or `NoRows` (kind `NotFound`) if there
  is none. It stops at that row, so an error that a later row would give
  is not seen. A statement that writes, such as `insert .. returning`,
  still runs to its end.
- Parameters are `sqlite.Value` — `Null`, `Int`, `Float`, `Text`,
  `Bytes`, `Bool` — bound in order to `?` placeholders. A `Bool` is
  stored as the integer 0 or 1, as SQLite has no bool storage class.
  There must be as many as the statement has placeholders. A text or blob
  over SQLite's length limit (1e9 bytes by default) is an error.
- Rows are read with typed getters by column number, or by name through
  `Index`. A getter fails on NULL, on a column of another type, or on a
  number out of range. `Float` also takes an `Int` column.
- A `DB` keeps the last 16 statements that read or write rows, and runs
  one again without preparing it when the SQL text is the same. So pass
  values as parameters rather than writing them into the text. A `DB`
  keeps nothing once it has run `attach`.
- `Ping`, `LastInsertRowID` and `BusyTimeout` cover the usual small
  needs. `Close` closes now; dropping a `DB` closes it too.

## Transactions

`Begin` on a `DB` starts a transaction. Everything done through the
returned `Tx` — `Exec`, `Query` and `QueryRow`, as on a `DB` — is held
until `Commit` keeps it or `Rollback` undoes it. A `Tx` that goes out
of scope without either is rolled back when it is dropped:

```alloy
tx := db.Begin()?
_ = tx.Exec("insert into t (n, name) values (?, ?)", sqlite.Value.Int(1), sqlite.Value.Text("Ann"))?
tx.Commit()?
```

`Commit` and `Rollback` take the `Tx`, so it can't be used after either.
A failed `Commit` rolls the transaction back.

`Begin` on a `Tx` starts a nested transaction, a savepoint inside the
outer one. Committing the nested `Tx` releases the savepoint into the
outer transaction; rolling it back undoes only what the nested `Tx`
did, and leaves the outer transaction live:

```alloy
inner := tx.Begin()?
_ = inner.Exec("delete from t where n = ?", sqlite.Value.Int(1))?
inner.Rollback()?
tx.Commit()?
```

A `Tx` borrows what began it, and the compiler holds you to that:

- A `DB` can't be closed, moved or dropped while a `Tx` of it is still
  live, and a `Tx` can't be returned from the function that owns the `DB`.
- A `Tx` can't be used, committed or rolled back while a nested `Tx` of
  it is live. Commit, roll back or drop the nested one first. Only one
  nested `Tx` of a `Tx` is live at a time.
- While a `Tx` may still be committed, rolled back or dropped, the `DB`
  can't be used: run everything through the `Tx`. For the rowid of an
  insert, use `insert .. returning` or `select last_insert_rowid()`.

SQLite can end a transaction by itself: `insert or rollback` does, and a
full disk or an I/O error can. So can your own `commit` or `rollback`
statement. The `Tx` notices, and from then on everything on it is an
error, `Commit` included. Don't use SQL text to release or roll back the
savepoints behind nested `Tx`s, which are named `alloy_tx_1`,
`alloy_tx_2` and so on: the next rollback of such a `Tx` rolls back the
whole transaction.

## Limits

- **One statement per call**, and parameters are `?` placeholders only.
  A string with a second statement is refused, and nothing of it runs.
  Semicolons and comments after the statement are fine.
- **One task at a time.** A `DB` is one connection, as pgx's `Conn` is.
  `Exec`, `Query`, `QueryRow`, `Begin`, `Ping` and `BusyTimeout` take
  `d mut DB`, so the compiler refuses to share one between tasks, and a
  function that uses them takes `db mut sqlite.DB`. Give each task a `DB`
  of its own, or share one through `mutex(db)`.
- **No type affinity surprises are hidden**: SQLite decides what type a
  column holds, so a value bound as `Text` reads back as `Text` only if
  the column kept it so.

## Tests

```
alloyc test drivers/sqlite
```

needs the development files installed, and skips nothing: without them
it fails to link, as any program using the driver would. The tests of
the driver in `tests/db_test.go` are skipped without them, except on
Linux CI, where they fail.
