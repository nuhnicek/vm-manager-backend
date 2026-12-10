package auth

import (
	"testing"
	"time"
)

func TestSessionValueRoundTrip(t *testing.T) {
	issued := time.Unix(1_800_000_000, 0)
	s := parseSession(sessionValue("u-1", "teacher", issued))
	if s.uuid != "u-1" || s.role != "teacher" || !s.issued.Equal(issued) {
		t.Fatalf("round trip: %+v", s)
	}
}

func TestParseLegacySessionValues(t *testing.T) {
	if s := parseSession("u-2|admin"); s.uuid != "u-2" || s.role != "admin" || !s.issued.IsZero() {
		t.Fatalf("two-part value: %+v", s)
	}
	if s := parseSession("u-3"); s.role != "student" {
		t.Fatalf("missing role should default to student: %+v", s)
	}
	if s := parseSession("u-4||garbage"); s.role != "student" || !s.issued.IsZero() {
		t.Fatalf("bad issued time should be ignored: %+v", s)
	}
}
