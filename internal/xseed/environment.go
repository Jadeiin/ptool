package xseed

import (
	"io"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/source"
)

type Environment struct {
	HTTP     httpx.Client
	Config   *config.Store
	Clients  *client.Manager
	Sites    *site.Manager
	Torrents *source.Reader
	Output   io.Writer
	Errors   io.Writer
}
