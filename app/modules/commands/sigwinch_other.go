//go:build windows

package commands

import "os"

func notifyWinch(chan<- os.Signal) {}
