package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"holdoutv2/harness"
)

var spec = harness.Spec{Name: "protobuf", Data: "testdata/descriptors.bin", Ops: 40000, Warmup: 2000, Load: load}

// relay decodes a message, edits it and re-encodes it, as a proxy or
// pipeline stage does.
type relay struct {
	inputs [][]byte

	hand bool
	msg  descriptorpb.FileDescriptorProto
	out  []byte
}

func load(mode, data string) (harness.Workload, error) {
	raw, err := os.ReadFile(data)
	if err != nil {
		return nil, err
	}
	p := &relay{hand: mode == "hand"}
	for len(raw) > 0 {
		if len(raw) < 4 || len(raw)-4 < int(binary.BigEndian.Uint32(raw)) {
			return nil, fmt.Errorf("truncated dataset")
		}
		n := int(binary.BigEndian.Uint32(raw))
		p.inputs = append(p.inputs, raw[4:4+n])
		raw = raw[4+n:]
	}
	return p, nil
}

func (p *relay) Inputs() int { return len(p.inputs) }

var marshal = proto.MarshalOptions{Deterministic: true}

func (p *relay) Op(i int, w io.Writer) error {
	if p.hand {
		// Unmarshal resets the message; the encode buffer is retained.
		if err := proto.Unmarshal(p.inputs[i], &p.msg); err != nil {
			return err
		}
		strip(&p.msg)
		out, err := marshal.MarshalAppend(p.out[:0], &p.msg)
		if err != nil {
			return err
		}
		p.out = out
		_, err = w.Write(out)
		return err
	}
	msg := new(descriptorpb.FileDescriptorProto)
	if err := proto.Unmarshal(p.inputs[i], msg); err != nil {
		return err
	}
	strip(msg)
	out, err := marshal.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

// strip removes JSON names and source info, the usual descriptor slimming.
func strip(f *descriptorpb.FileDescriptorProto) {
	f.SourceCodeInfo = nil
	for _, m := range f.MessageType {
		for _, field := range m.Field {
			field.JsonName = nil
		}
	}
}
