package main

import (
	"bytes"
	"testing"

	"app/internal/preset"
)

// A freshly generated site must look the same after switching away and back.
func TestShippedPresetOutput(t *testing.T) {
	for _, name := range []string{"nord", "fjord", "vingard"} {
		t.Run(name, func(t *testing.T) {
			dir := "../../kits/" + name + "/"
			css, err := preset.Render(name, read(t, dir+"themes/"+name+"/theme.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(css, read(t, dir+"public/css/theme.css")) {
				t.Fatal("kit stylesheet differs from activated preset")
			}
		})
	}
}
