package app_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// -no-rc is read before flag parsing; it must accept every boolean spelling
// flag.Parse does, and an explicit CLI value must beat STRUCTALIGN_NO_RC.
func TestRunNoRCParsesLikeFlag(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		args    []string
		summary bool // RC sets summary = true, so the line shows when RC loads
	}{
		{"cli -no-rc=T", "", []string{"-no-rc=T"}, false},
		{"cli -no-rc=TRUE", "", []string{"-no-rc=TRUE"}, false},
		{"env TRUE", "TRUE", nil, false},
		{"env t", "t", nil, false},
		{"cli false beats env", "1", []string{"-no-rc=false"}, true},
		{"cli 0 beats env", "true", []string{"--no-rc=0"}, true},
		{"no setting loads RC", "", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("STRUCTALIGN_NO_RC", c.env)
			args := append(append([]string{}, c.args...), "-type=Mixed", "pkg")

			stdout, _ := runWithRC(t, "summary = true\n", args...)
			if c.summary {
				assert.Contains(t, stdout, "Summary:")
			} else {
				assert.NotContains(t, stdout, "Summary:")
			}
		})
	}
}
