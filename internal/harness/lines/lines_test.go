package lines_test

import (
	"bufio"
	"errors"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/harness/lines"
)

func TestReadAcceptsCapAndRejectsOver(t *testing.T) {
	const max = 8
	br := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", max)+"\n"+strings.Repeat("b", max+1)+"\n"), 4)

	line, n, err := lines.Read(br, max)
	if err != nil || string(line) != strings.Repeat("a", max) || n != max+1 {
		t.Fatalf("first line = %q n=%d err=%v", line, n, err)
	}
	line, n, err = lines.Read(br, max)
	if !errors.Is(err, lines.ErrTooLong) || line != nil || n != max+2 {
		t.Fatalf("second line = %q n=%d err=%v, want ErrTooLong", line, n, err)
	}
}
