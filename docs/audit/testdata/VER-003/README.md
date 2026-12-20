# VER-003: `verify -differential -format=json` exits 0 on failure

Program: the DIFF-001 shape (callee read after the proposed release) with a `fmt.Println`.

```sh
go run ./cmd/golife verify -differential -dir docs/audit/testdata/VER-003 . ; echo "text exit=$?"
go run ./cmd/golife verify -differential -format=json -dir docs/audit/testdata/VER-003 . > /tmp/v.json; echo "json exit=$?"
python3 -c "import json;print('ok =',json.load(open('/tmp/v.json'))['ok'])"
```
Observed at the pinned revision: `text exit=1`, `json exit=0`, `ok = False`.
Code: `cmd/golife/verify.go:141-149` (returns 0 after encoding) versus `verify.go:255` (returns 1 only in text mode).
