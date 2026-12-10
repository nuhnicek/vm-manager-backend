package pkg

import "testing"

func TestHashAndVerifyBcrypt(t *testing.T) {
	h, err := HashPassword("s3cret-heslo")
	if err != nil {
		t.Fatal(err)
	}
	if !isBcrypt(h) {
		t.Fatalf("expected bcrypt hash, got %q", h)
	}
	if ok, up := VerifyPassword(h, "s3cret-heslo"); !ok || up {
		t.Fatalf("correct password: ok=%v needsUpgrade=%v", ok, up)
	}
	if ok, _ := VerifyPassword(h, "wrong"); ok {
		t.Fatal("wrong password accepted")
	}
}

func TestVerifyLegacySHA256(t *testing.T) {
	legacy := SHA256("admin") // format stored by older versions
	ok, up := VerifyPassword(legacy, "admin")
	if !ok || !up {
		t.Fatalf("legacy hash: ok=%v needsUpgrade=%v, want true,true", ok, up)
	}
	if ok, _ := VerifyPassword(legacy, "Admin"); ok {
		t.Fatal("wrong password accepted for legacy hash")
	}
	if ok, _ := VerifyPassword("", ""); ok {
		t.Fatal("empty stored hash must never verify")
	}
}

func TestNewSessionTokenIsRandom(t *testing.T) {
	a, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewSessionToken()
	if len(a) != 64 || a == b {
		t.Fatalf("unexpected tokens %q %q", a, b)
	}
}
