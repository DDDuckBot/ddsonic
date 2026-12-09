package main

// ddsonic (#327): "ddsonic --cobol-generator", alone on the command line,
// prints a small COBOL program to stdout and exits 0. It is read before
// anything else: no config, no IPC, no player, no network. It is
// deliberately left out of help and shell completion.

import (
	"io"
	"os"
)

// cobolGeneratorFlag is the hidden option.
const cobolGeneratorFlag = "--cobol-generator"

// cobolSource is the fixed-form COBOL program the option prints.
const cobolSource = `       IDENTIFICATION DIVISION.
       PROGRAM-ID. DUCKSONIC.
       PROCEDURE DIVISION.
           DISPLAY "Thank you for using ddsonic!"
           DISPLAY " "
           DISPLAY "This little music player is a labor of love."
           DISPLAY "I hope it brings you as much joy as"
           DISPLAY "building it has brought me."
           DISPLAY " "
           DISPLAY "Enjoy the music."
           DISPLAY " "
           DISPLAY "Your fellow music nerd,"
           DISPLAY "DaphnisDuck"
           DISPLAY " "
           DISPLAY "P.S. They wouldn't let me build a"
           DISPLAY "COBOL compiler. This is a compromise."
           STOP RUN.
`

// cobolGenerator reports whether args, with the program name first, is the
// hidden option alone, and if so writes the program to stdout.
func cobolGenerator(args []string) (bool, error) {
	if len(args) != 2 || args[1] != cobolGeneratorFlag {
		return false, nil
	}
	_, err := io.WriteString(os.Stdout, cobolSource)
	return true, err
}
