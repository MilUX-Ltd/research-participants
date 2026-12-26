package core

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Windows takes no notice of the permissions Go gives when it makes a file. Who
// can read one comes from an access list, which a new file copies from its folder.
// Outside someone's own profile that often lets in everyone who uses the computer.

// privateDir makes the folder if it is not there, for this account alone. An empty
// folder that someone made for the kit is treated the same way. One with other
// things in it, or a whole drive, is left as it is.
func privateDir(dir string) error {
	inside, err := os.ReadDir(dir)
	if err == nil && (len(inside) > 0 || filepath.Dir(absolute(dir)) == absolute(dir)) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return onlyMe(dir, "OICI") // what is made inside later gets the same list
}

// openPrivate opens a file that only this account can use, making it if need be.
func openPrivate(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		return nil, err
	}
	if err := onlyMe(path, ""); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// privateCopy lets only this account use a file that something else has written.
// A shared network folder may refuse. The copy is still good, so say so and go on.
func privateCopy(path string) error {
	if err := onlyMe(path, ""); err != nil {
		log.Printf("WARNING: %v. Check who can open that folder.", err)
	}
	return nil
}

// onlyMe replaces an access list with this account, the system and administrators,
// as in someone's own profile. Administrators could let themselves in anyway.
func onlyMe(path, inherit string) error {
	if !keepsAccess(path) {
		log.Printf("WARNING: the drive that holds %s cannot limit who reads it. Anyone who can use the drive can read what is there.", path)
		return nil
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("D:P(A;%[1]s;FA;;;%[2]s)(A;%[1]s;FA;;;SY)(A;%[1]s;FA;;;BA)", inherit, user.User.Sid))
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return fmt.Errorf("could not make %s private to this account: %w", path, err)
	}
	return nil
}

// keepsAccess says whether a drive has access lists. Many USB sticks do not.
func keepsAccess(path string) bool {
	name, err := windows.UTF16PtrFromString(absolute(path))
	if err != nil {
		return true
	}
	root := make([]uint16, windows.MAX_LONG_PATH)
	if windows.GetVolumePathName(name, &root[0], uint32(len(root))) != nil {
		return true
	}
	var flags uint32
	if windows.GetVolumeInformation(&root[0], nil, 0, nil, nil, &flags, nil, 0) != nil {
		return true
	}
	return flags&windows.FILE_PERSISTENT_ACLS != 0
}
