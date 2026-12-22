package challenge172

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Retired says whether a fix has ended an entry, and why it ends or stays. It
// ends only if every tool it names, with every flag list it names, was asked and
// passed. Any other answer needs a person: the entry stays as it is.
func (k Known) Retired(recs []Record) (ends bool, why string) {
	state, _ := SlotsState(recs)
	var shown, other, missing []string
	for _, tool := range k.Tools {
		for _, flags := range k.Flags {
			asked := strings.TrimSpace(tool + " " + flags)
			found := false
			for _, r := range recs {
				if r.Tool != tool || strings.Join(r.Flags, " ") != flags || !k.about(r) {
					continue
				}
				found = true
				switch {
				case k.matches(r):
					shown = appendNew(shown, asked)
				case r.Strategy == "slots" && k.Kind == "rewrite" && state == slotsDisabled:
					return false, slotsDisabled + ", so the run cannot tell"
				case !r.Clean():
					other = appendNew(other, asked+": "+r.ExecutionStatus+", "+clip(r.Detail, 200))
				}
			}
			if !found {
				missing = append(missing, asked)
			}
		}
	}
	switch {
	case len(shown) > 0 && len(shown) == len(k.Tools)*len(k.Flags):
		return false, "still shown"
	case len(shown) > 0:
		return false, "still shown by " + strings.Join(shown, "; ") + ": narrow the entry"
	case len(other) > 0:
		return false, "shows something else now: " + strings.Join(other, "; ")
	case len(missing) > 0:
		return false, "not checked with " + strings.Join(missing, "; ")
	}
	return true, "every tool and flag list it names passes"
}

// Unpin takes the lines of retired entries out of a pin file, so that such an entry
// cannot come back without a change of the pins.
func Unpin(path string, gone []Known) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	for _, k := range gone {
		text = strings.Replace(text, k.pin()+"\n", "", 1)
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// RemoveKnown takes the entries with these indexes out of
// known_discrepancies.json of a challenge directory. The text of the others
// stays as it is.
func RemoveKnown(module string, drop map[int]bool) error {
	path := filepath.Join(module, "known_discrepancies.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var all []json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	var kept [][]byte
	for i, e := range all {
		if !drop[i] {
			kept = append(kept, e)
		}
	}
	for i := range drop {
		if i < 0 || i >= len(all) {
			return fmt.Errorf("%s has no entry %d", path, i)
		}
	}
	text := []byte("[]\n")
	if len(kept) > 0 {
		text = append(append([]byte("[\n "), bytes.Join(kept, []byte(",\n "))...), "\n]\n"...)
	}
	if !json.Valid(text) {
		return errors.New("the shortened list is not JSON")
	}
	return os.WriteFile(path, text, 0o644)
}
