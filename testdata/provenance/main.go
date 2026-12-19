package main

import (
	"encoding/json"
	"fmt"
	"reflect"
)

type Comment struct {
	Author string
	Score  int
	Text   string
	note   []byte
}

type Post struct {
	ID       int
	Title    string
	Tags     []string
	Comments []Comment
	Metadata map[string]string
	Parent   *Post
	Extra    any
	Skipped  string `json:"-"`
	hidden   []byte
}

type Custom struct{ Raw []byte }

func (c *Custom) UnmarshalJSON(b []byte) error { c.Raw = append(c.Raw[:0], b...); return nil }

type WithCustom struct {
	Name string
	C    Custom
}

// DecodeFresh decodes into a fresh aggregate.
func DecodeFresh(data []byte) Post {
	var p Post
	_ = json.Unmarshal(data, &p)
	return p
}

// DecodeInto decodes into a caller-provided destination.
func DecodeInto(data []byte, p *Post) error { return json.Unmarshal(data, p) }

func DecodeCustom(data []byte) WithCustom {
	var w WithCustom
	_ = json.Unmarshal(data, &w)
	return w
}

// DecodeUnknown decodes into an interface value: the destination type is
// whatever the caller passed.
func DecodeUnknown(data []byte, dst any) error { return json.Unmarshal(data, dst) }

func Create() reflect.Value {
	return reflect.New(reflect.TypeOf(Post{}))
}

func CreateSlice(t reflect.Type) reflect.Value { return reflect.MakeSlice(t, 0, 4) }

func main() {
	data := []byte(`{"ID":1,"Title":"t","Tags":["a"],"Comments":[{"Author":"x","Score":1,"Text":"y"}],"Metadata":{"k":"v"}}`)
	p := DecodeFresh(data)
	var q Post
	_ = DecodeInto(data, &q)
	w := DecodeCustom([]byte(`{"Name":"n","C":"raw"}`))
	var u Post
	_ = DecodeUnknown(data, &u)
	fmt.Println(len(p.Comments), len(q.Tags), w.Name, len(u.Tags), Create().Elem().Kind(), CreateSlice(reflect.TypeOf([]int{})).Len())
}
