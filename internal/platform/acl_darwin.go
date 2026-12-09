package platform

/*
#include <errno.h>
#include <sys/acl.h>

static int keybox_acl_empty(int fd) {
	acl_t acl = acl_get_fd_np(fd, ACL_TYPE_EXTENDED);
	if (acl == NULL) {
		return errno == ENOENT;
	}
	acl_t empty = acl_init(0);
	ssize_t size = acl_size(acl);
	int no_entries = empty != NULL && size > 0 && size == acl_size(empty);
	if (empty != NULL) {
		acl_free(empty);
	}
	acl_free(acl);
	return no_entries;
}
*/
import "C"

import "os"

// Darwin extended ACLs can grant access beyond mode bits. Inspect the opened
// object and fail closed if there is an ACL entry or it cannot be verified.
func privateACL(file *os.File) bool {
	return C.keybox_acl_empty(C.int(file.Fd())) != 0
}
