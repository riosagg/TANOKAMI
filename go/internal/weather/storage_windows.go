package weather

import "tanokami/internal/winsecret"

func readConfig(path string) ([]byte, error)     { return winsecret.Read(path) }
func writeConfig(path string, data []byte) error { return winsecret.Write(path, data) }
