package content

// FormOption is one choice of a select, radio, checkboxes, image choice, or
// ranking form field.
type FormOption struct {
	// Value is what is stored when the option is chosen.
	Value string
	// Label is what the visitor sees: the value when none is written.
	Label string
	// Image is an asset path, for an image choice; "" for none.
	Image string
}

// FormOptions reads the "options" config of a form field, in the order
// written, as the field's type reads it: a list of values, a list of
// {value, label, image} objects, or a map of value to label (sorted by
// value). It returns an error saying what a valid value looks like when the
// config is missing, empty, or malformed, so a field of a form that passed
// [Form.Check] never fails.
func FormOptions(f Field) ([]FormOption, error) {
	opts, err := formOptions(f)
	if err != nil {
		return nil, err
	}
	out := make([]FormOption, len(opts))
	for i, o := range opts {
		out[i] = FormOption{Value: o.value, Label: o.label, Image: o.image}
	}

	return out, nil
}
