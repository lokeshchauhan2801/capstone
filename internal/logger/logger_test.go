package logger

import "testing"

func TestNew(t *testing.T) {
	tests := []struct {
		env, level string
		wantErr    bool
	}{
		{"development", "debug", false},
		{"production", "warn", false},
		{"production", "loud", true},
	}
	for _, tt := range tests {
		t.Run(tt.env+"/"+tt.level, func(t *testing.T) {
			l, err := New(tt.env, tt.level)
			if (err != nil) != tt.wantErr {
				t.Fatalf("New() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if got := l.Level().String(); got != tt.level {
				t.Errorf("level = %s, want %s", got, tt.level)
			}
		})
	}
}
