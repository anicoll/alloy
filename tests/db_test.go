package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// driverDir is the SQLite driver in this repository, as an absolute path.
func driverDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "..", "drivers", "sqlite")
}

// sqliteProbe skips the test where a program can't link -lsqlite3. CI's
// Linux jobs install it, so there the test fails instead.
func sqliteProbe(t *testing.T) {
	t.Helper()
	probe := exec.Command("clang", "-x", "c", "-", "-lsqlite3", "-o", os.DevNull)
	probe.Stdin = strings.NewReader("int main(void) { return 0; }\n")
	if out, err := probe.CombinedOutput(); err != nil {
		if os.Getenv("CI") != "" && runtime.GOOS == "linux" {
			t.Fatalf("SQLite's development files are not installed: %s", out)
		}
		t.Skipf("SQLite's development files are not installed: %s", out)
	}
}

const sqliteApp = `package main

import (
	"fmt"
	"github.com/anicoll/alloy/drivers/sqlite"
)

func work(name string) Result[void] {
	db := sqlite.Open("app.db")?
	_ = db.Exec("create table if not exists t (n integer, name text, score real, data blob, flag integer, note text)")?
	_ = db.Exec("delete from t")?
	_ = db.Exec("insert into t values (?, ?, ?, ?, ?, ?)", sqlite.Value.Int(1), sqlite.Value.Text("Ann"), sqlite.Value.Float(9.5), sqlite.Value.Bytes([]byte{1, 2, 3}), sqlite.Value.Bool(true), sqlite.Value.Null)?
	_ = db.Exec("insert into t values (?, ?, ?, ?, ?, ?)", sqlite.Value.Int(2), sqlite.Value.Text("Bob"), sqlite.Value.Float(7.25), sqlite.Value.Bytes([]byte{}), sqlite.Value.Bool(false), sqlite.Value.Text("hi"))?
	tag := db.Exec("update t set score = score + 1 where n = ?", sqlite.Value.Int(1))?
	fmt.Println(name, "changed", tag.RowsAffected)
	rows := db.Query("select n, name, score, flag, note, data from t order by n")?
	for rows.Next() {
		r := rows.Row()?
		fmt.Println(name, r.Int(0)?, r.Text(1)?, r.Float(2)?, r.Bool(3)?, r.IsNull(4), r.Bytes(5)?)
	}
	row := db.QueryRow("select name from t where n = ?", sqlite.Value.Int(2))?
	fmt.Println(name, row.Text(0)?)
	fmt.Println(name, "no-row:", db.QueryRow("select name from t where n = 99"))
	return Ok()
}

func abandoned(db mut sqlite.DB) Result[void] {
	tx := db.Begin()?
	_ = tx.Exec("insert into t (n, name) values (?, ?)", sqlite.Value.Int(9), sqlite.Value.Text("Ghost"))?
	return Ok()
}

func main() Result[void] {
	fmt.Println(work("main"))
	scope {
		t := go work("task")
		fmt.Println(t.wait())
	}
	db := sqlite.Open("app.db")?
	fmt.Println("reopened:", db.QueryRow("select name from t where n = 1")?.Text(0)?)
	bad := sqlite.Open("bad.db")?
	fmt.Println("bad ping:", bad.Ping())
	fmt.Println("bad query:", bad.Query("select 1 from t"))
	tx := db.Begin()?
	_ = tx.Exec("insert into t (n, name) values (?, ?)", sqlite.Value.Int(3), sqlite.Value.Text("Cid"))?
	tx.Commit()?
	fmt.Println("tx committed:", db.QueryRow("select count(*) from t")?.Int(0)?)
	rx := db.Begin()?
	_ = rx.Exec("insert into t (n, name) values (?, ?)", sqlite.Value.Int(4), sqlite.Value.Text("Dee"))?
	rx.Rollback()?
	fmt.Println("tx rolled back:", db.QueryRow("select count(*) from t")?.Int(0)?)
	abandoned(db)?
	fmt.Println("tx abandoned:", db.QueryRow("select count(*) from t")?.Int(0)?)
	return Ok()
}
`

// TestSQLiteDriver runs the driver in this repository against files and
// in a task, plain and under the address sanitizer. A damaged file gives
// errors, not a panic.
func TestSQLiteDriver(t *testing.T) {
	r := newRunner(t)
	sqliteProbe(t)
	moduleCache(t)
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"alloy.mod":  "module example.com/ann/app\n\nrequire github.com/anicoll/alloy/drivers/sqlite v1.0.0\nreplace github.com/anicoll/alloy/drivers/sqlite => " + driverDir(t) + "\nallow-c github.com/anicoll/alloy/drivers/sqlite\n",
		"main.alloy": sqliteApp,
	})
	if err := os.WriteFile(filepath.Join(app, "bad.db"), []byte("this is not a database at all, just text"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"main changed 1\nmain 1 Ann 10.5 true true [1 2 3]\nmain 2 Bob 7.25 false false []\nmain Bob",
		"task changed 1\ntask 1 Ann 10.5 true true [1 2 3]\ntask 2 Bob 7.25 false false []\ntask Bob",
		"no-row: Err(sqlite: no rows in result set)",
		"reopened: Ann",
		"bad ping: Err(sqlite: prepare: file is not a database)",
		"bad query: Err(sqlite: prepare: file is not a database)",
		"tx committed: 3",
		"tx rolled back: 3",
		"tx abandoned: 3",
		"\nOk\n",
	}
	r.run(app, 0, args("run ."), want...)
	r.run(app, 0, args("run --sanitize=address ."), want...)
}

// TestSQLiteDriverAlloyTests runs the driver's own _test.alloy tests.
func TestSQLiteDriverAlloyTests(t *testing.T) {
	r := newRunner(t)
	sqliteProbe(t)
	r.run(driverDir(t), 0, args("test -v ."), "TestRoundTrip", "TestQueryRow", "TestErrors", "TestChanged", "TestTx", "TestNested", "TestEndedBySQLite", "TestSavepointGone", "TestCommitFails", "TestParameterCount", "TestClosed", "TestRowsAffected", "TestOneStatement", "TestTooLong", "TestReuse", "TestQueryRowWrites", "TestShadowed", "TestAttached", "ok")
}

// TestSQLiteDriverNeedsAllowC: the shipped driver calls C, so a program
// that uses it without an allow-c line is refused.
func TestSQLiteDriverNeedsAllowC(t *testing.T) {
	r := newRunner(t)
	sqliteProbe(t)
	moduleCache(t)
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"alloy.mod":  "module example.com/ann/app\n\nrequire github.com/anicoll/alloy/drivers/sqlite v1.0.0\nreplace github.com/anicoll/alloy/drivers/sqlite => " + driverDir(t) + "\n",
		"main.alloy": "package main\n\nimport \"github.com/anicoll/alloy/drivers/sqlite\"\n\nfunc main() {\n\t_, _ = sqlite.Open(\":memory:\")\n}\n",
	})
	r.run(app, 1, args("check ."), "calls C", "add to alloy.mod:  allow-c github.com/anicoll/alloy/drivers/sqlite")
}

// sqliteProgram is a module that uses the driver, with main as its only file.
func sqliteProgram(t *testing.T, main string) string {
	t.Helper()
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"alloy.mod":  "module example.com/ann/app\n\nrequire github.com/anicoll/alloy/drivers/sqlite v1.0.0\nreplace github.com/anicoll/alloy/drivers/sqlite => " + driverDir(t) + "\nallow-c github.com/anicoll/alloy/drivers/sqlite\n",
		"main.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"github.com/anicoll/alloy/drivers/sqlite\"\n)\n\n" + main,
	})
	return app
}

// TestSQLiteTxMisuse: programs that use a Tx where it could go wrong are
// refused by the compiler. check needs no C library.
func TestSQLiteTxMisuse(t *testing.T) {
	r := newRunner(t)
	moduleCache(t)
	for name, c := range map[string]struct{ main, want string }{
		"tx_outlives_db": {`func begin() Result[sqlite.Tx] {
	db := sqlite.Open(":memory:")?
	return db.Begin()
}

func main() Result[void] {
	stale := begin()?
	fmt.Println(stale.Exec("insert into t values (1)"))
	return Ok()
}
`, `cannot return a reference to local variable "db"`},
		"tx_after_close": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	db.Close()
	fmt.Println(tx.QueryRow("select 1"))
	return Ok()
}
`, `cannot change "db" while "tx" still refers to it`},
		"parent_commits_before_child": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	child := tx.Begin()?
	fmt.Println(tx.Commit())
	fmt.Println(child.Commit())
	return Ok()
}
`, `cannot move "tx" while "child" still refers to it`},
		"parent_used_before_child_ends": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	child := tx.Begin()?
	fmt.Println(tx.Exec("select 1"))
	fmt.Println(child.Commit())
	return Ok()
}
`, `cannot change "tx" while "child" still refers to it`},
		"two_children": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	a := tx.Begin()?
	b := tx.Begin()?
	fmt.Println(a.Commit(), b.Commit())
	return Ok()
}
`, `cannot change "tx" while "a" still refers to it`},
		"child_outlives_parent": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	held := []sqlite.Tx{}
	tx := db.Begin()?
	held.append(tx.Begin()?)
	fmt.Println(len(held))
	return Ok()
}
`, `"tx" does not live long enough`},
		"child_returned_past_parent": {`func child(db mut sqlite.DB) Result[sqlite.Tx] {
	tx := db.Begin()?
	return tx.Begin()
}

func main() Result[void] {
	db := sqlite.Open(":memory:")?
	c := child(db)?
	fmt.Println(c.Commit())
	return Ok()
}
`, `cannot return a reference to local variable "tx"`},
		"db_exec_while_tx": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	fmt.Println(db.Exec("commit"))
	fmt.Println(tx.Commit())
	return Ok()
}
`, `cannot change "db" while "tx" still refers to it`},
		"two_tasks_one_db": {`func use(db mut sqlite.DB) {
	fmt.Println(db.Exec("select 1"))
}

func main() Result[void] {
	db := sqlite.Open(":memory:")?
	scope {
		go use(db)
		go use(db)
	}
	return Ok()
}
`, `cannot change "db" while a running task still refers to it`},
		"shared_db_can_not_query": {`func use(db sqlite.DB) {
	fmt.Println(db.Query("select 1"))
}

func main() Result[void] {
	db := sqlite.Open(":memory:")?
	use(db)
	return Ok()
}
`, `can't call db.Query: it changes db, but the parameter only borrows it`},
		"commit_twice": {`func main() Result[void] {
	db := sqlite.Open(":memory:")?
	tx := db.Begin()?
	fmt.Println(tx.Commit())
	fmt.Println(tx.Rollback())
	return Ok()
}
`, `use of moved value "tx"`},
	} {
		t.Run(name, func(t *testing.T) {
			r.run(sqliteProgram(t, c.main), 1, args("check ."), c.want)
		})
	}
}
