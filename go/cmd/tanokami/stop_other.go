//go:build !windows

package main

import "os"

func listenForDesktopStop(chan<- os.Signal) {}
