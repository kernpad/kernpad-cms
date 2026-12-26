package auth

import "testing"

func TestOverridesDenyAndRestore(t *testing.T) {
	t.Cleanup(func() { _ = SetOverrides("") })
	if err := SetOverrides(`{"editor":["content:create"]}`); err != nil {
		t.Fatal(err)
	}
	if !Can("editor", PermContentCreate) {
		t.Fatal("expected content:create allowed")
	}
	if Can("editor", PermContentPublish) {
		t.Fatal("expected content:publish denied by override")
	}
	if !Can("super_admin", PermUserManage) {
		t.Fatal("super_admin must always keep permissions")
	}
	if err := SetOverrides(`{"editor":["not:a:perm"]}`); err != nil {
		t.Fatal(err)
	}
	if Can("editor", "not:a:perm") {
		t.Fatal("unknown permissions must be ignored")
	}
	_ = SetOverrides("")
	if !Can("editor", PermContentPublish) {
		t.Fatal("expected built-in permissions after reset")
	}
}
