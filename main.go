package main

import (
	"log"

	"cswitch/cli"
)

func main() {
	cmd := cli.TakeArgs()
	info, err := cmd.GetInfo()
	if err != nil {
		log.Fatalln(err)
	}
	err = cmd.HandleCmd(&info)
	if err != nil {
		log.Fatalln(err)
	}
}
