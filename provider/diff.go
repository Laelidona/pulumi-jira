package provider

import (
	"reflect"
	"slices"
	"strings"

	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/infer"
)

// setOpt writes an optional input into a request body. When the input was removed
// but the previous state held a value, it writes clear instead: Jira keeps any field
// an update leaves out, so leaving it out would never clear it.
func setOpt[T any](b map[string]any, key string, in, prev *T, clear any) {
	switch {
	case in != nil:
		b[key] = *in
	case prev != nil:
		b[key] = clear
	}
}

// orEmpty is setOpt for typed bodies whose string pointers are sent as "" to clear.
func orEmpty(in, prev *string) *string {
	if in == nil && prev != nil {
		empty := ""
		return &empty
	}
	return in
}

// diffSpec says how diffInputs compares the inputs of one resource.
type diffSpec struct {
	// replace lists the inputs whose change replaces the resource.
	replace []string
	// sets lists the list inputs compared as sets: order does not matter.
	sets []string
	// same overrides the comparison of one input.
	same map[string]func(old, new any) bool
}

// diffInputs compares every `pulumi:` input of two args structs, so a custom Diff
// cannot forget a field. A required string that is empty in the new inputs is an
// unknown value during preview (for example the id of a resource being replaced): it
// is reported as a replacement for a replace field and skipped otherwise.
func diffInputs(old, new any, spec diffSpec) map[string]p.PropertyDiff {
	diff := map[string]p.PropertyDiff{}
	ov, nv := reflect.ValueOf(old), reflect.ValueOf(new)
	for _, f := range inputFields(ov.Type()) {
		name, _, _ := strings.Cut(f.tag, ",")
		a, b := ov.FieldByIndex(f.index), nv.FieldByIndex(f.index)
		if b.Kind() == reflect.String && b.String() == "" && !strings.Contains(f.tag, "optional") {
			if slices.Contains(spec.replace, name) {
				diff[name] = p.PropertyDiff{Kind: p.UpdateReplace, InputDiff: true}
			}
			continue // unknown during preview
		}
		var same bool
		switch {
		case spec.same[name] != nil:
			same = spec.same[name](a.Interface(), b.Interface())
		case slices.Contains(spec.sets, name):
			same = sameSet(a, b)
		default:
			same = reflect.DeepEqual(a.Interface(), b.Interface())
		}
		if same {
			continue
		}
		kind := p.Update
		if slices.Contains(spec.replace, name) {
			kind = p.UpdateReplace
		}
		diff[name] = p.PropertyDiff{Kind: kind, InputDiff: true}
	}
	return diff
}

type inputField struct {
	index []int
	tag   string
}

// inputFields lists the fields tagged `pulumi:`, following embedded structs.
func inputFields(t reflect.Type) []inputField {
	var out []inputField
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			for _, sub := range inputFields(f.Type) {
				out = append(out, inputField{append([]int{i}, sub.index...), sub.tag})
			}
			continue
		}
		if tag, ok := f.Tag.Lookup("pulumi"); ok {
			out = append(out, inputField{[]int{i}, tag})
		}
	}
	return out
}

// sameSet compares two slices as multisets of their elements.
func sameSet(a, b reflect.Value) bool {
	if a.Len() != b.Len() {
		return false
	}
	used := make([]bool, b.Len())
	for i := range a.Len() {
		found := false
		for j := range b.Len() {
			if !used[j] && reflect.DeepEqual(a.Index(i).Interface(), b.Index(j).Interface()) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// diffResponse turns a detailed diff into the infer answer.
func diffResponse(diff map[string]p.PropertyDiff, deleteBeforeReplace bool) infer.DiffResponse {
	replace := false
	for _, d := range diff {
		replace = replace || d.Kind == p.UpdateReplace
	}
	return infer.DiffResponse{HasChanges: len(diff) > 0, DetailedDiff: diff, DeleteBeforeReplace: replace && deleteBeforeReplace}
}
