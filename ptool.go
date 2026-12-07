package main

import (
	"os"
	_ "time/tzdata"

	"github.com/sagan/ptool/cmd"
	"github.com/sagan/ptool/internal/util/osutil"
)

func main() {
	osutil.Init()
	os.Exit(cmd.Execute(os.Args[1:]))
}
