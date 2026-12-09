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
           DISPLAY "Hi friends,"
           DISPLAY " "
           DISPLAY "Thank you so much for taking a look at ddsonic."
           DISPLAY "This is truly a passion project for me--"
           DISPLAY "I am building my dream music player,"
           DISPLAY "and I hope you will find it pretty awesome, too."
           DISPLAY " "
           DISPLAY "From one music nerd to another..."
           DISPLAY "Best wishes,"
           DISPLAY "DaphnisDuck"
           DISPLAY " "
           DISPLAY "P.S. I tried to build in a COBOL compiler"
           DISPLAY "but they just wouldn't let me!"
           DISPLAY "This is the compromise ;-)"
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
