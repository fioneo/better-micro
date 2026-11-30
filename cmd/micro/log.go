package main

import (
	"log"
	"os"

	"github.com/micro-editor/micro/v2/internal/util"
)

// NullWriter simply sends writes into the void
type NullWriter struct{}

// Write is empty
func (NullWriter) Write(data []byte) (n int, err error) {
	return 0, nil
}

// InitLog sets up the debug log system for micro if it has been enabled by compile-time variables,
// and main logger micro.log in temporary directory
func InitLog(path string) {
	// Debug logger
	log.SetOutput(NullWriter{})

	if util.Debug == "ON" {
		f, err := os.OpenFile("log.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, util.FileMode)
		if err != nil {
			log.Fatalf("error opening file: %v", err)
		}
		log.SetOutput(f)
		log.Println("Micro started")
	}

	// Main logger
	_ = os.Remove(path)

	f, err := os.Create(path)
	if err != nil {
		log.Fatalf("create log file: %v", err)
	}

	logger := log.New(f, "", log.LstdFlags)
	logger.SetOutput(f)

	util.Logger = logger
}
