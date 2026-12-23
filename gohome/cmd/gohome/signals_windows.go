package main

import "os"

// Windows has no background runs yet, so these signals are left as they are.
func notifyHangup(chan<- os.Signal) {}

func notifyStop(chan<- os.Signal) {}
