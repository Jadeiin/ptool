package cookiecloud

import (
	"io"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/transport"
)

type Environment struct {
	Config     *config.Store
	Sites      *site.Manager
	Network    transport.Options
	Output     io.Writer
	Confirm    func(string) bool
	ApplySites func([]*config.SiteConfigStruct) error
}
