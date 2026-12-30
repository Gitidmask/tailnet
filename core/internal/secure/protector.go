package secure

type Protector interface {
	Protect(plaintext []byte) ([]byte, error)
	Unprotect(protected []byte) ([]byte, error)
}

func DefaultProtector() Protector {
	return defaultProtector()
}
