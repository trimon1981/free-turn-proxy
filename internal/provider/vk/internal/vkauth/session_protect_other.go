//go:build !windows

package vkauth

func protectSessionData(plain []byte) ([]byte, error) {
	return plain, nil
}

func unprotectSessionData(stored []byte) ([]byte, error) {
	return stored, nil
}
