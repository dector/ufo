package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestCheckManifestVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		wantErr string
	}{
		{name: "current", version: "0.0.1"},
		{name: "older", version: "0.0.0", wantErr: `unsupported manifest version "0.0.0"`},
		{name: "newer", version: "0.0.2", wantErr: `unsupported manifest version "0.0.2"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkManifest(fmt.Sprintf(`artil v=%q {}`, tt.version))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("checkManifest: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("checkManifest error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}
