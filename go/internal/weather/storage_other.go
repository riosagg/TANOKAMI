//go:build !windows

package weather

import "errors"

func readConfig(string) ([]byte, error) { return nil, errors.ErrUnsupported }
func writeConfig(string, []byte) error  { return errors.ErrUnsupported }
