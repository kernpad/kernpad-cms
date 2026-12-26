package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func openOTPStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(db.SQLite, filepath.Join(t.TempDir(), "otp.db"), "")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func TestEmailOTPLifecycle(t *testing.T) {
	st := openOTPStore(t)
	ctx := context.Background()
	hash := store.HashToken("123456")
	if err := st.CreateEmailOTP(ctx, "ch1", hash, time.Minute); err != nil {
		t.Fatal(err)
	}
	ok, err := st.ConsumeEmailOTP(ctx, "ch1", store.HashToken("000000"))
	if err != nil || ok {
		t.Fatalf("wrong code accepted: ok=%v err=%v", ok, err)
	}
	ok, err = st.ConsumeEmailOTP(ctx, "ch1", hash)
	if err != nil || !ok {
		t.Fatalf("right code rejected: ok=%v err=%v", ok, err)
	}
	if ok, _ := st.ConsumeEmailOTP(ctx, "ch1", hash); ok {
		t.Fatal("code reused")
	}
}

func TestEmailOTPExpiry(t *testing.T) {
	st := openOTPStore(t)
	ctx := context.Background()
	if err := st.CreateEmailOTP(ctx, "ch2", store.HashToken("654321"), -time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.ConsumeEmailOTP(ctx, "ch2", store.HashToken("654321")); ok {
		t.Fatal("expired code accepted")
	}
}
