// nx_t_lib_owner_param: the owner comes from the caller; the one caller analysed makes a fresh owner, the program passes its own.
// Analysed: ./nx_t_lib_owner_param/lib. Run: ./nx_t_lib_owner_param/app.
// Package lib attaches records to owners.
package lib

// Rec is one record.
type Rec struct {
	N     int
	Owner *Owner
}

// Owner knows its first record.
type Owner struct{ First *Rec }

func attach(r *Rec) {
	if r.Owner.First == nil {
		r.Owner.First = r
	}
}

// Fill attaches n records to o.
func Fill(n int, o *Owner) {
	for i := range n {
		r := &Rec{}
		r.N = i + 1
		r.Owner = o
		attach(r)
	}
}

// Try is the only use in this package.
func Try() { Fill(2, &Owner{}) }
