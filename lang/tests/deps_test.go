package tests

// These tests run a compiler that they build themselves. go test doesn't see
// that, and without this import would report an old result as (cached) after a
// change to the compiler, its library or the runtime.
import _ "github.com/anicoll/alloy/lang/driver"
