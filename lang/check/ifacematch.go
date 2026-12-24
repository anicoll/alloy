package check

import "github.com/anicoll/alloy/lang/types"

func (f *fn) notIface(t *types.Type) string {
	return "a type pattern needs an interface value, not a " + f.c.ts(t)
}
