// Command shadow provides tooling to record, replay and diff Telegram
// updates between the legacy bot (v2) and the next generation (v3).
package main

import (
	"fmt"
	"os"
)

func usage() {
	fmt.Fprint(os.Stderr, `uso: shadow <comando> [flags]

comandos:
  record   proxy que grava updates recebidos (com redaction) e repassa ao webhook da v2
  replay   reenvia updates gravados para um webhook alvo (v2 ou v3)
  mockapi  servidor falso da Bot API que registra as chamadas de saída do bot
  diff     compara dois registros de chamadas de saída e aponta divergências
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "record":
		err = runRecord(os.Args[2:])
	case "replay":
		err = runReplay(os.Args[2:])
	case "mockapi":
		err = runMockAPI(os.Args[2:])
	case "diff":
		err = runDiff(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
