package backup

import "testing"

func TestExecutionState(t *testing.T) {
	release, err := KeepAwake()
	if err != nil {
		t.Fatal(err)
	}
	release()
}
