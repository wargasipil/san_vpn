package state

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A directory locked for administrators lists SYSTEM and Administrators
// only, inherits nothing from its parent (ProgramData lets every user read),
// and passes the same list on to what is created inside. It runs unelevated:
// the owner of a directory may always read and change its list.
func TestRestrictAdmins(t *testing.T) {
	dir := t.TempDir()
	if err := restrict(dir, true); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	got := sd.String()
	// Let the test's cleanup delete it again.
	t.Cleanup(func() {
		open, _ := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
		dacl, _, _ := open.DACL()
		_ = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	})
	if !strings.HasPrefix(got, "D:P") {
		t.Errorf("inherits from its parent: %s", got)
	}
	for _, ace := range []string{"(A;OICI;FA;;;SY)", "(A;OICI;FA;;;BA)"} {
		if !strings.Contains(got, ace) {
			t.Errorf("%s lacks %s", got, ace)
		}
	}
	if n := strings.Count(got, "(A;"); n != 2 {
		t.Errorf("%d entries, want SYSTEM and Administrators only: %s", n, got)
	}

	// Without admins nothing changes: the relay's folder in the user's profile.
	other := t.TempDir()
	before, _ := windows.GetNamedSecurityInfo(other, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err := restrict(other, false); err != nil {
		t.Fatal(err)
	}
	after, _ := windows.GetNamedSecurityInfo(other, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if before.String() != after.String() {
		t.Errorf("restrict without admins changed %s to %s", before, after)
	}
}
