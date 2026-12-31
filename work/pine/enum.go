package pine

import (
	"cmp"
	"math"
	"slices"
)

// An enum is a type of the script's own whose values are its fields:
// enum name, its fields below it, each perhaps = "its title". A value is
// its field's place, a number the compiler knows as of the enum, so ==,
// switch and map keys take it as a number and str.tostring as its title.
type enumT struct {
	name   string
	fields []string
	titles []string // the field's name when it has none
}

func (c *compiler) declareEnum(st *enumS) error {
	if c.types[st.name] != nil || c.enums[st.name] != nil {
		return errAt(st.t, "The type %s is already defined", st.name)
	}
	e := &enumT{name: st.name}
	for i, f := range st.fields {
		if slices.Contains(e.fields, f.text) {
			return errAt(f, "The field %s is there twice", f.text)
		}
		title := f.text
		if x := st.titles[i]; x != nil {
			v, err := c.expr(x, c.global)
			if err != nil {
				return err
			}
			if !v.konst || v.k != kStr {
				return errAt(x.at(), "An enum field's title must be fixed text")
			}
			title = v.ks
		}
		e.fields, e.titles = append(e.fields, f.text), append(e.titles, title)
	}
	c.enums[st.name] = e
	return nil
}

// value is the field name of e, as name.field reads it.
func (e *enumT) value(field string, t token) (cx, error) {
	i := slices.Index(e.fields, field)
	if i < 0 {
		return cx{}, errAt(t, "%s has no field %s", e.name, field)
	}
	v := konstX(float64(i))
	v.obj, v.tok = e.name, t
	return v, nil
}

// title is the title of the field at v; na's, "".
func (e *enumT) title(v float64) string {
	if math.IsNaN(v) || v < 0 || int(v) >= len(e.titles) {
		return ""
	}
	return e.titles[int(v)]
}

// enumInput is what input.enum lists: the fields of options, those of e
// for none, as their titles, a field with an empty one by its name; and
// where def is among them.
func (e *enumT) enumInput(options []float64, def float64) (fields []int, labels []string, at int) {
	if options == nil {
		for i := range e.fields {
			options = append(options, float64(i))
		}
	}
	for _, o := range options {
		i := int(o)
		fields = append(fields, i)
		labels = append(labels, cmp.Or(e.titles[i], e.fields[i]))
	}
	return fields, labels, max(slices.Index(fields, int(def)), 0)
}
