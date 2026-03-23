package box

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/spf13/cobra"

	"go.octolab.org/toolset/indexit/internal/box"
)

func putCommand() *cobra.Command {
	var in box.Input
	cmd := &cobra.Command{Use: "put BOX.it FILE", Short: "Add a file or replace it explicitly, reading - from stdin", Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			input := in
			input.Path = args[1]
			if input.Name == "" {
				if input.Path == "-" {
					return errors.New("--name is required for stdin")
				}
				input.Name = filepath.Base(input.Path)
			}
			if c.Flags().Changed("if-revision") && input.Expected == "" {
				return errors.New("expected a nonempty revision")
			}
			input.Stdin = c.InOrStdin()
			return box.Put(c.Context(), args[0], input)
		}}
	cmd.Flags().StringVar(&in.Name, "name", "", "member name (defaults to the input basename)")
	cmd.Flags().StringVar(&in.Expected, "if-revision", "", "replace only this revision")
	cmd.Flags().BoolVar(&in.Replace, "replace", false, "allow replacement of an existing member")
	cmd.MarkFlagsMutuallyExclusive("replace", "if-revision")
	return cmd
}

func addEdits(root *cobra.Command) {
	root.AddCommand(&cobra.Command{Use: "rm BOX.it NAME", Short: "Record a logical deletion, keeping the entry protected", Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error { return box.Remove(c.Context(), args[0], args[1]) }})
	root.AddCommand(&cobra.Command{Use: "compact BOX.it", Short: "Return reusable pages to the filesystem", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error { return box.Compact(c.Context(), args[0]) }})
	for _, action := range []struct{ verb, short string }{{"omit", "Drop local bytes after checking the matching full copy"}, {"restore", "Fetch an omitted revision from the matching full copy"}} {
		root.AddCommand(&cobra.Command{Use: action.verb + " PROJECTION.it NAME FULL.it", Short: action.short, Args: cobra.ExactArgs(3),
			RunE: func(c *cobra.Command, args []string) error {
				return box.Presence(c.Context(), args[0], args[1], args[2], action.verb == "restore")
			}})
	}
}

func extractCommand() *cobra.Command {
	return reading("extract BOX.it NAME OUTPUT", "Verify and extract one member without overwriting", cobra.ExactArgs(3), func(c *cobra.Command, a *box.Archive, args []string) error {
		return a.Extract(c.Context(), args[0], args[1])
	})
}

func syncCommand() *cobra.Command {
	var apply, deletes bool
	cmd := &cobra.Command{Use: "sync FULL.it PROJECTION.it", Short: "Plan two-way changes or apply them transactionally", Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, args []string) error {
			var actions []box.Action
			var err error
			switch {
			case apply:
				actions, err = box.Sync(c.Context(), args[0], args[1], deletes)
			case deletes:
				return errors.New("--allow-deletes requires --apply")
			default:
				actions, err = box.Plan(args[0], args[1])
			}
			if err != nil {
				return err
			}
			return json.NewEncoder(c.OutOrStdout()).Encode(actions)
		}}
	cmd.Flags().BoolVar(&apply, "apply", false, "apply the current plan if conflict-free")
	cmd.Flags().BoolVar(&deletes, "allow-deletes", false, "allow explicit removals to propagate with --apply")
	return cmd
}
