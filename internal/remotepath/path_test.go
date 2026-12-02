package remotepath

import "testing"

func TestShellExpression(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{input: "/root/project with space", want: "'/root/project with space'"},
		{input: "~/project with space", want: `"$HOME"/'project with space'`},
		{input: "~", want: `"$HOME"`},
		{input: "relative/project", wantErr: true},
		{input: "", wantErr: true},
	}
	for _, tt := range tests {
		got, err := ShellExpression(tt.input)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ShellExpression(%q) error = nil", tt.input)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ShellExpression(%q) = %q, %v; want %q", tt.input, got, err, tt.want)
		}
	}
}
