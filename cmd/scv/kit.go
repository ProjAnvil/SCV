package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/cli"
	"github.com/projanvil/scv/internal/core/kit"
)

// newKitCmd exposes the skill and command kit embedded in the binary.
func newKitCmd(o *cli.Options) *cobra.Command {
	var lang, root, source string
	cmd := &cobra.Command{
		Use:   "kit",
		Short: "Inspect and materialize the embedded SCV skill kit",
	}
	list := &cobra.Command{
		Use:   "list",
		Short: "List assets and commands carried by this binary",
		RunE: func(cmd *cobra.Command, args []string) error {
			names, err := kit.Names(kitLang(lang))
			if err != nil {
				return err
			}
			k, err := kit.Load(kitLang(lang), source)
			if err != nil {
				return err
			}
			scripts := make([]string, 0, len(k.Scripts))
			for name := range k.Scripts {
				scripts = append(scripts, name)
			}
			sort.Strings(scripts)
			return emit(os.Stdout, map[string]any{
				"source":   kitSource(source),
				"lang":     kitLang(lang),
				"count":    len(names),
				"assets":   names,
				"scripts":  scripts,
				"commands": k.Commands,
			})
		},
	}
	list.Flags().StringVar(&lang, "lang", "en", "kit language (en or zh-cn)")
	list.Flags().StringVar(&source, "skill-source", "", "read from a checkout directory instead of the embedded kit")

	materialize := &cobra.Command{
		Use:   "materialize",
		Short: "Write the kit into <root>/.woca/skills/scv",
		RunE: func(cmd *cobra.Command, args []string) error {
			if root == "" {
				return fmt.Errorf("set --root")
			}
			dest, err := kit.Materialize(root, kitLang(lang), source)
			if err != nil {
				return err
			}
			return emit(os.Stdout, map[string]any{"status": "ok", "dest": dest, "source": kitSource(source)})
		},
	}
	materialize.Flags().StringVar(&root, "root", "", "woca config root")
	materialize.Flags().StringVar(&lang, "lang", "en", "kit language (en or zh-cn)")
	materialize.Flags().StringVar(&source, "skill-source", "", "read from a checkout directory instead of the embedded kit")

	cmd.AddCommand(list, materialize)
	return cmd
}

func kitLang(lang string) string {
	if lang == "zh" || lang == "zh-cn" {
		return "zh-cn"
	}
	return "en"
}

func kitSource(source string) string {
	if source == "" {
		return "embedded"
	}
	return source
}

func emit(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
