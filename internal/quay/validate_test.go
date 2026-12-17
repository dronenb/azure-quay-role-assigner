package quay

import "testing"

func TestIsEntraGroupID(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"valid lowercase uuid", "f47ac10b-58cc-4372-a567-0e02b2c3d479", true},
		{"valid uppercase uuid", "F47AC10B-58CC-4372-A567-0E02B2C3D479", true},
		{"with surrounding whitespace", "  f47ac10b-58cc-4372-a567-0e02b2c3d479  ", true},
		{"not a uuid", "myteam", false},
		{"empty string", "", false},
		{"missing hyphens", "f47ac10b58cc4372a5670e02b2c3d479", false},
		{"too short", "f47ac10b-58cc-4372-a567-0e02b2c3d47", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsEntraGroupID(tt.in); got != tt.want {
				t.Errorf("IsEntraGroupID(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
