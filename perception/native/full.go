//go:build full

package main

import (
	"github.com/odvcencio/gotreesitter/grammars/c_sharp"
	"github.com/odvcencio/gotreesitter/grammars/kotlin"
	"github.com/odvcencio/gotreesitter/grammars/php"
	"github.com/odvcencio/gotreesitter/grammars/ruby"
)

func init() {
	grammars[".cs"] = grammar{"csharp", c_sharp.Language}
	grammars[".kt"] = grammar{"kotlin", kotlin.Language}
	grammars[".kts"] = grammars[".kt"]
	grammars[".php"] = grammar{"php", php.Language}
	grammars[".rb"] = grammar{"ruby", ruby.Language}
}
