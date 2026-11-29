package main

import (
	"os"

	"example.com/aihr/hrms/internal/platform/documentparser"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(20)
	}
	os.Exit(documentparser.RunWorker(os.Args[1], os.Stdin, os.Stdout, "/usr/bin/pdftotext"))
}
