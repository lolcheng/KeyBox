package platform

import "os"

// On Linux an extended POSIX ACL is bounded by the mode's group permission
// mask. With a zero mask the owner-only check also excludes named ACL grants.
func privateACL(*os.File) bool { return true }
