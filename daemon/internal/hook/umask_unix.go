package hook

import "syscall"

// umaskRestrict impede que o socket nasça legível por outros usuários, mesmo por um instante.
func umaskRestrict() func() {
	old := syscall.Umask(0o177)
	return func() { syscall.Umask(old) }
}
