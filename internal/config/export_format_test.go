package config

import "testing"

// Validate applies the --output rule (export.FormatName) to export_format: it
// normalizes case and falls back to json for an unknown value, so the export
// key never gets a format it cannot write (viaduct#45). Empty stays empty: the
// key is unset and the export writes JSON.
func TestValidate_ExportFormat(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"json", "json"},
		{"csv", "csv"},
		{"dot", "dot"},
		{"graphviz", "dot"},
		{"JSON", "json"},
		{"Csv", "csv"},
		{"DOT", "dot"},
		{" csv ", "csv"},
		{"", ""},
		{"yaml", "json"},
		{"jsn", "json"},
		{"json/../../../tmp/x.sh", "json"},
		{"../csv", "json"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			c := Default()
			c.ExportFormat = tc.in
			Validate(c)
			if c.ExportFormat != tc.want {
				t.Errorf("Validate: ExportFormat %q became %q, want %q", tc.in, c.ExportFormat, tc.want)
			}
		})
	}
}
