package main

import (
	"fmt"
	"os"

	"example.com/event_log_parser/eventlog"
)

func main() {
	outputJSON := false
	rawArgs := os.Args[1:]
	logFiles := make([]string, 0, len(rawArgs))
	for _, a := range rawArgs {
		if a == "--json" || a == "-json" {
			outputJSON = true
		} else if a == "--help" || a == "-help" || a == "-h" {
			fmt.Fprintf(os.Stderr, "Usage: %s [--json] <log_file> [<log_file> ...]\n", os.Args[0])
			fmt.Fprintln(os.Stderr, "\nParse five-choice task event logs and generate statistics.")
			fmt.Fprintln(os.Stderr, "\nOptions:")
			fmt.Fprintln(os.Stderr, "  --json   Output as JSON instead of formatted report")
			os.Exit(0)
		} else {
			logFiles = append(logFiles, a)
		}
	}

	if len(logFiles) == 0 {
		fmt.Fprintln(os.Stderr, "Error: no log files specified")
		fmt.Fprintf(os.Stderr, "Usage: %s [--json] <log_file> [<log_file> ...]\n", os.Args[0])
		os.Exit(1)
	}

	results := map[string]map[string]interface{}{}
	order := []string{}

	for _, logFile := range logFiles {
		parser := eventlog.NewEventLogParser()
		stats, err := parser.ParseFile(logFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading %s: %v\n", logFile, err)
			continue
		}
		results[logFile] = stats
		order = append(order, logFile)
	}

	if len(results) == 0 {
		fmt.Fprintln(os.Stderr, "Error: No files were successfully parsed")
		os.Exit(1)
	}

	if outputJSON {
		var out []byte
		var err error

		if len(results) == 1 {
			out, err = eventlog.MarshalStats(results[order[0]])
		} else {
			out, err = eventlog.MarshalMultiStats(results, order)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error serialising JSON: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(string(out))
	} else {
		sep := "================================================================================"
		for i, logFile := range order {
			if len(order) > 1 {
				if i > 0 {
					fmt.Print("\n\n\n")
				}
				fmt.Println(sep)
				fmt.Printf("FILE: %s\n", logFile)
				fmt.Println(sep)
				fmt.Println()
			}
			fmt.Println(eventlog.FormatReport(results[logFile]))
		}
	}
}
