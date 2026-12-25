package main

import "os"

func notifyHangup(chan<- os.Signal) {}

func notifyStop(chan<- os.Signal) {}
