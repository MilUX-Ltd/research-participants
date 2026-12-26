package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// readers lists who the access list of a file or folder names, and says whether it
// also takes in whoever its folder lets in.
func readers(t *testing.T, path string) (who []string, inherits bool) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	list := sd.String()
	for _, m := range regexp.MustCompile(`\([^()]*;([^;()]+)\)`).FindAllStringSubmatch(list, -1) {
		who = append(who, m[1])
	}
	return who, !strings.HasPrefix(list, "D:P")
}

// AT-52: on Windows, only the person who runs the kit, the system and administrators
// can open what it writes, even in a folder that lets everyone in.
func TestFilesArePrivateOnWindows(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	me := user.User.Sid.String()
	open := t.TempDir()
	if out, err := exec.Command("icacls", open, "/grant", "*S-1-1-0:(OI)(CI)F").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	private := func(path string) {
		t.Helper()
		who, _ := readers(t, path)
		if len(who) == 0 {
			t.Errorf("%s has no access list", path)
		}
		for _, w := range who {
			// The short name LA stands for the computer's first administrator.
			if w != me && w != "SY" && w != "BA" && w != "LA" {
				t.Errorf("%s can open %s", w, path)
			}
		}
	}
	// The test is worth something only if an ordinary file here is open to everyone.
	plain := filepath.Join(open, "plain.txt")
	os.WriteFile(plain, []byte("x"), 0o600)
	if who, _ := readers(t, plain); !strings.Contains(strings.Join(who, " "), "WD") {
		t.Fatalf("an ordinary file is open only to %v", who)
	}

	// A folder the kit makes, and an empty one that someone made for it.
	made, empty := filepath.Join(open, "made", "data"), filepath.Join(open, "empty")
	os.Mkdir(empty, 0o700)
	for _, dir := range []string{made, empty} {
		s := startIn(t, dir)
		s.admin("government")
		for _, name := range []string{"", "participants.key", "participants.db", "participants.db-wal", "participants.db-shm"} {
			private(filepath.Join(dir, name))
		}
		if _, inherits := readers(t, dir); inherits {
			t.Errorf("%s also takes in whoever its folder lets in", dir)
		}
	}

	// A folder with other things in it keeps its own access list. The key and the
	// database are still private.
	key := filepath.Join(open, "elsewhere.key")
	used := filepath.Join(open, "used")
	os.Mkdir(used, 0o700)
	os.WriteFile(filepath.Join(used, "notes.txt"), []byte("x"), 0o600)
	s := startIn(t, used, "PARTICIPANTS_KEY_FILE="+key)
	private(key)
	private(filepath.Join(used, "participants.db"))
	if who, _ := readers(t, filepath.Join(used, "notes.txt")); !strings.Contains(strings.Join(who, " "), "WD") {
		t.Error("changed who can read a file that is not the kit's")
	}

	copied := filepath.Join(open, "backup.db")
	cmd := exec.Command(program, "backup", copied)
	cmd.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir, "PARTICIPANTS_KEY_FILE="+key)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	private(copied)
}
