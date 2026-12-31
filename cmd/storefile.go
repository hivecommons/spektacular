package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/hivecommons/spektacular/internal/artifact"
	"github.com/hivecommons/spektacular/internal/config"
	"github.com/hivecommons/spektacular/internal/identifier"
	"github.com/hivecommons/spektacular/internal/metadata"
	"github.com/hivecommons/spektacular/internal/output"
	"github.com/hivecommons/spektacular/internal/repo"
	"github.com/hivecommons/spektacular/internal/store"
	"github.com/spf13/cobra"
)

// storeDirFunc selects the configured, project-root-relative directory that a
// `file` subcommand group operates within.
type storeDirFunc func(config.Config) string

// writeValidator checks a document's body, stripped of front matter, before a
// `file write` stores it. addr is the address being written.
type writeValidator func(cfg config.Config, addr artifact.Address, body []byte) error

// storeFileKind describes one `file` subcommand group: which kind of document
// it addresses, which configured directory holds it, and the per-kind rules
// newStoreFileCmd applies.
//
// requireID gates ID-prefix validation on write. Spec is where an ID is born
// (resolved by ResolveIdentifier before spec new ever calls this write path),
// so `spec file` leaves it false. Plan and changelog names must reuse that
// same spec ID rather than mint their own, so `plan file` and `changelog file`
// set it: a write whose feature lacks an ID matching the configured
// spec.id_method scheme is rejected.
//
// repoRouted adds an optional `--repo <name>` flag to write, read, and list:
// when set, the command operates on the named member repo's own changelog
// store (rooted at the resolved repo, namespaced by the project name) instead
// of the central one, and writes are auto-stamped with provenance front
// matter. Only the changelog group opts in.
//
// validate, when non-nil, checks a document's body before it is stored. A
// refusal returns before anything is written, so the stored document is left
// exactly as it was. Only the plan group sets one.
type storeFileKind struct {
	kind       artifact.Kind
	short      string
	dir        storeDirFunc
	requireID  bool
	repoRouted bool
	validate   writeValidator
	// preDelete, when non-nil, may refuse a delete before anything is
	// removed. Only the spec group sets one: a spec still listed by an epic
	// cannot be deleted.
	preDelete func(cfg config.Config, st store.Store, storePath string) error
}

// stripLeadingFrontmatterBlocks removes zero or more leading YAML frontmatter
// blocks from raw. Each `<kind> file write` is idempotent under repeated
// invocation: the caller may pass source content that already carries a
// frontmatter block (e.g. because they cp'd a stored artifact), and the write
// handler must treat that block as prior metadata to be discarded so
// metadata.Merge can prepend a single, freshly-authored block. Malformed or
// absent frontmatter is not an error — Split returns the input unchanged and
// the loop terminates.
func stripLeadingFrontmatterBlocks(raw []byte) []byte {
	body := raw
	for {
		fm, next, err := metadata.Split(body)
		if err != nil || fm == nil {
			return body
		}
		body = next
	}
}

// metadataOptsForDocumentStatus parses the shared `--document-status` flag
// value into an UpdateOptions payload. An empty value means "no document
// status change" (Merge picks the default for a fresh write and preserves an
// existing artifact's status, blank included); any other value must be one of
// the four document statuses, and is rejected with an actionable error
// otherwise.
func metadataOptsForDocumentStatus(raw string) (metadata.UpdateOptions, error) {
	if raw == "" {
		return metadata.UpdateOptions{}, nil
	}
	s, err := parseDocumentStatusFlag(raw)
	if err != nil {
		return metadata.UpdateOptions{}, err
	}
	return metadata.UpdateOptions{DocumentStatus: &s}, nil
}

// validateIDPrefix checks that a feature name carries an ID matching the
// configured spec.id_method scheme (e.g. "000034_feature" for counter,
// "20260709062525-feature" for timestamp). Plan and changelog entries must
// reuse the ID minted for their originating spec rather than mint their own,
// so a write whose feature lacks a matching ID is rejected with guidance to
// reuse the spec's ID.
func validateIDPrefix(cfg config.Config, feature string) error {
	if identifier.HasPrefix(cfg.Spec.IDMethod, feature) {
		return nil
	}
	return output.NewError("missing_id_prefix",
		fmt.Sprintf("%q has no ID prefix matching the configured spec.id_method (%q) — reuse the ID from the originating spec's name rather than inventing a new one", feature, cfg.Spec.IDMethod)).
		WithResource(feature).
		WithNextAction(fmt.Sprintf("Find the originating spec's ID (run `%s spec file list`) and prefix this name with it, matching spec.id_method's format.", cfg.Command))
}

// storeFileStore builds a store rooted at the project root and returns it
// alongside the configured directory the `file` subcommands resolve paths
// against.
func storeFileStore(dir storeDirFunc) (store.Store, string, error) {
	root, err := projectRoot()
	if err != nil {
		return nil, "", err
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, "", err
	}
	return store.NewSourceStore(root, "project"), dir(cfg), nil
}

// repoRoutedStore builds a store rooted at the named member repo, targeting
// that repo's own configured changelog directory namespaced by the project's
// name — the routing derived per-repo changelog entries write through. A
// missing or broken footprint surfaces as the standard repair offer.
func repoRoutedStore(repoName string) (store.Store, string, error) {
	root, err := projectRoot()
	if err != nil {
		return nil, "", err
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, "", err
	}
	set, err := repo.New(cfg, root, repoGit)
	if err != nil {
		return nil, "", err
	}
	resolved, err := set.Resolve(repoName)
	if err != nil {
		if refusal := formatRefusal(err); refusal != nil {
			return nil, "", refusal
		}
		var fpErr *repo.FootprintError
		if errors.As(err, &fpErr) {
			return nil, "", output.NewError(
				"repo_footprint",
				fpErr.Error(),
			).WithResource(fpErr.Root).
				WithNextAction(fmt.Sprintf("run `%s repo add --data '{\"name\":%q}'` to repair the repo's footprint", cfg.Command, repoName))
		}
		return nil, "", err
	}

	rc, err := config.RepoConfigFromYAMLFile(filepath.Join(resolved.Root, config.RepoConfigFileName))
	if err != nil {
		return nil, "", err
	}
	dir := filepath.Join(rc.Changelog.Config.Directory, cfg.Name)
	return store.NewSourceStore(resolved.Root, "repo:"+repoName), dir, nil
}

// provenanceOpts returns the merge options a repo-routed changelog write is
// stamped with: the project's name and source, plus the spec and plan
// identifiers, which are the feature name itself (the plan-slug-equals-
// spec-slug convention). Stamping is mechanical and CLI-owned so derived
// entries always carry reliable provenance regardless of what the staged
// body contains.
func provenanceOpts(cfg config.Config, feature string) metadata.UpdateOptions {
	return metadata.UpdateOptions{
		Project:       cfg.Name,
		ProjectSource: cfg.Source,
		Spec:          feature,
		Plan:          feature,
	}
}

// newStoreFileCmd builds a `file` subcommand group (write, read, delete, list,
// set-document-status) for one kind of document. It backs `spec file`,
// `plan file` and `changelog file`, which differ only in the storeFileKind
// they are built from.
//
// Every verb addresses a document by name, never by path: a spec or
// changelog record by the feature's bare name, a plan document by the
// feature and a document name as two arguments. Each verb parses its
// arguments through artifact.Parse before it touches a store, so a name
// carrying an extension or a joined path is refused with the same command
// correctly spelled and the store is left untouched. What list prints as
// `name` is exactly what the other verbs accept.
func newStoreFileCmd(k storeFileKind) *cobra.Command {
	fileCmd := &cobra.Command{Use: "file", Short: k.short, RunE: runUnknownSubcommand}

	// resolveStore picks the central store or, when repoRouted and the
	// command's --repo flag is set, the named member repo's store. base is
	// the store-relative folder of the config file declaring that store,
	// which reported locations are made relative to.
	resolveStore := func(repoName string) (st store.Store, storeDir, base string, err error) {
		if repoName == "" {
			st, storeDir, err = storeFileStore(k.dir)
			return st, storeDir, centralLocationBase, err
		}
		st, storeDir, err = repoRoutedStore(repoName)
		return st, storeDir, "", err
	}

	// parse turns a verb's arguments into an address, rendering a parse
	// failure as a refusal that restates the command correctly spelled.
	parse := func(cmd *cobra.Command, args []string) (artifact.Address, error) {
		addr, err := artifact.Parse(k.kind, args)
		if err != nil {
			return artifact.Address{}, addressRefusal(cmd, k.kind, args, err)
		}
		return addr, nil
	}

	docArgs := cobra.ExactArgs(1)
	addrUse := "<feature>"
	if k.kind == artifact.KindPlan {
		// A single argument must reach the parser so a feature with no
		// document gets the actionable document_required refusal rather
		// than cobra's generic arity error.
		docArgs = cobra.RangeArgs(1, 2)
		addrUse = "<feature> <document>"
	}

	var (
		fromPath           string
		documentStatusFlag string
		writeRepoName      string
	)
	write := &cobra.Command{
		Use:   "write " + addrUse,
		Short: "Write the contents of a source file into the store",
		Args:  docArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := parse(cmd, args)
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			if k.requireID {
				if err := validateIDPrefix(cfg, addr.Feature); err != nil {
					return err
				}
			}
			st, storeDir, _, err := resolveStore(writeRepoName)
			if err != nil {
				return err
			}
			content, err := os.ReadFile(fromPath)
			if err != nil {
				return fmt.Errorf("reading source file %q: %w", fromPath, err)
			}
			storePath := addr.StorePath(storeDir)
			existing, err := st.Read(storePath)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			opts, err := metadataOptsForDocumentStatus(documentStatusFlag)
			if err != nil {
				return err
			}
			if writeRepoName != "" {
				prov := provenanceOpts(cfg, addr.Feature)
				opts.Project = prov.Project
				opts.ProjectSource = prov.ProjectSource
				opts.Spec = prov.Spec
				opts.Plan = prov.Plan
			}
			body := stripLeadingFrontmatterBlocks(content)
			// An empty body would replace the stored document with nothing,
			// as `--from /dev/null` once did to a plan's research document
			// mid-run. Removing a document is `file delete`'s job.
			if len(bytes.TrimSpace(body)) == 0 {
				return output.NewError("empty_document",
					fmt.Sprintf("%q has no content to write to %s", fromPath, addressString(addr))).
					WithResource(addressString(addr)).
					WithNextAction(fmt.Sprintf("stage the whole document at the --from path and write it again; to remove a document, run `%s file delete %s`", k.kind, addressString(addr)))
			}
			if k.validate != nil {
				if err := k.validate(cfg, addr, body); err != nil {
					return err
				}
			}
			merged, err := metadata.Merge(existing, body, opts)
			if err != nil {
				return output.NewError("metadata_merge_failed", err.Error()).WithResource(addressString(addr))
			}
			return st.Write(storePath, merged)
		},
	}
	write.Flags().StringVar(&fromPath, "from", "", "Path to the source file whose contents will be written into the store")
	_ = write.MarkFlagRequired("from")
	write.Flags().StringVar(&documentStatusFlag, "document-status", "", "Optional document status to apply: one of "+documentStatusValues())

	var readRepoName string
	read := &cobra.Command{
		Use:   "read " + addrUse,
		Short: "Read a document from the store and write it to stdout",
		Args:  docArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := parse(cmd, args)
			if err != nil {
				return err
			}
			st, storeDir, _, err := resolveStore(readRepoName)
			if err != nil {
				return err
			}
			content, err := st.Read(addr.StorePath(storeDir))
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return addressNotFound(cmd, addr)
				}
				return err
			}
			_, err = cmd.OutOrStdout().Write(content)
			return err
		},
	}

	del := &cobra.Command{
		Use:   "delete " + addrUse,
		Short: "Delete a document from the store",
		Args:  docArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := parse(cmd, args)
			if err != nil {
				return err
			}
			st, storeDir, err := storeFileStore(k.dir)
			if err != nil {
				return err
			}
			if k.preDelete != nil {
				cfg, err := loadConfig()
				if err != nil {
					return err
				}
				if err := k.preDelete(cfg, st, addr.StorePath(storeDir)); err != nil {
					return err
				}
			}
			return st.Delete(addr.StorePath(storeDir))
		},
	}

	var (
		listDocumentStatus string
		listCreatedAfter   string
		listCreatedBefore  string
		listClosedAfter    string
		listClosedBefore   string
		listRepoName       string
	)
	listUse, listArgs := "list", cobra.NoArgs
	if k.kind == artifact.KindPlan {
		listUse, listArgs = "list [<feature>]", cobra.MaximumNArgs(1)
	}
	list := &cobra.Command{
		Use:   listUse,
		Short: "List documents in the store by name, optionally filtered by metadata",
		Args:  listArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			filter, err := parseListFilter(listDocumentStatus, listCreatedAfter, listCreatedBefore, listClosedAfter, listClosedBefore)
			if err != nil {
				return err
			}
			// Plans list feature folders; one plan's listing, specs and
			// changelog records list document files.
			want := artifact.EntryFile
			feature := ""
			if k.kind == artifact.KindPlan {
				want = artifact.EntryFeatureDir
				if len(args) > 0 {
					feature, err = artifact.ParseFeature(k.kind, args[0])
					if err != nil {
						return addressRefusal(cmd, k.kind, args, err)
					}
					want = artifact.EntryFile
				}
			}
			st, storeDir, base, err := resolveStore(listRepoName)
			if err != nil {
				return err
			}
			path := storeDir
			if feature != "" {
				path = artifact.FeatureDir(storeDir, feature)
			}
			entries, err := st.List(path)
			if err != nil {
				if feature != "" && errors.Is(err, store.ErrNotFound) {
					return addressNotFound(cmd, artifact.Address{Kind: k.kind, Feature: feature})
				}
				return err
			}
			files := make([]map[string]any, 0, len(entries))
			for _, e := range entries {
				name, ok := artifact.NameFromEntry(e.Name, e.IsDir, want)
				if !ok {
					continue
				}
				entryPath := filepath.Join(path, e.Name)
				item := map[string]any{
					"name": name,
					"path": reportedLocation(base, entryPath),
				}
				// modified_at is the store's modification time for the entry
				// itself: a file's content change, or for a directory the
				// last child added or removed. It is omitted when the backend
				// cannot report one, and it is never workflow activity.
				if !e.ModTime.IsZero() {
					item["modified_at"] = e.ModTime.UTC().Format(time.RFC3339)
				}
				var fm *metadata.Metadata
				if !e.IsDir {
					raw, readErr := st.Read(entryPath)
					if readErr == nil {
						if parsed, _, splitErr := metadata.Split(raw); splitErr == nil && parsed != nil {
							fm = parsed
							item["created_date"] = parsed.CreatedDate.Format("2006-01-02")
							item["document_status"] = string(parsed.DocumentStatus)
							if !parsed.ClosedDate.IsZero() {
								item["closed_date"] = parsed.ClosedDate.Format("2006-01-02")
							}
							// Only an unattended spec awaiting its review
							// carries the key, so every other listing is
							// unchanged.
							if parsed.Unreviewed {
								item["unreviewed"] = true
							}
						}
					}
				}
				if filter.active() {
					if e.IsDir || fm == nil {
						continue
					}
					if !filter.matches(*fm) {
						continue
					}
				}
				files = append(files, item)
			}
			return output.Write(cmd.OutOrStdout(), map[string]any{"files": files}, "")
		},
	}
	list.Flags().StringVar(&listDocumentStatus, "document-status", "", "Filter to artifacts whose document status matches; one of "+documentStatusValues())
	list.Flags().StringVar(&listCreatedAfter, "created-after", "", "Filter to artifacts whose created_date is on or after this YYYY-MM-DD date")
	list.Flags().StringVar(&listCreatedBefore, "created-before", "", "Filter to artifacts whose created_date is on or before this YYYY-MM-DD date")
	list.Flags().StringVar(&listClosedAfter, "closed-after", "", "Filter to artifacts whose closed_date is on or after this YYYY-MM-DD date")
	list.Flags().StringVar(&listClosedBefore, "closed-before", "", "Filter to artifacts whose closed_date is on or before this YYYY-MM-DD date")

	if k.repoRouted {
		const repoFlagHelp = "Route through the named registered repo's own changelog store instead of the central one"
		write.Flags().StringVar(&writeRepoName, "repo", "", repoFlagHelp)
		read.Flags().StringVar(&readRepoName, "repo", "", repoFlagHelp)
		list.Flags().StringVar(&listRepoName, "repo", "", repoFlagHelp)
	}

	var setDocumentStatusFlag string
	setDocumentStatus := &cobra.Command{
		Use:   "set-document-status " + addrUse,
		Short: "Update the document status of a stored artifact without rewriting its body",
		Args:  docArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := parse(cmd, args)
			if err != nil {
				return err
			}
			cfg, err := loadConfig()
			if err != nil {
				return err
			}
			if k.requireID {
				if err := validateIDPrefix(cfg, addr.Feature); err != nil {
					return err
				}
			}
			opts, err := metadataOptsForDocumentStatus(setDocumentStatusFlag)
			if err != nil {
				return err
			}
			if opts.DocumentStatus == nil {
				return output.NewError("missing_document_status",
					"--document-status is required for set-document-status").
					WithNextAction(fmt.Sprintf("Pass --document-status with one of %s.", documentStatusValues()))
			}
			st, storeDir, err := storeFileStore(k.dir)
			if err != nil {
				return err
			}
			storePath := addr.StorePath(storeDir)
			existing, err := st.Read(storePath)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return addressNotFound(cmd, addr)
				}
				return err
			}
			body := existing
			if _, split, splitErr := metadata.Split(existing); splitErr == nil {
				body = split
			}
			merged, err := metadata.Merge(existing, body, opts)
			if err != nil {
				return output.NewError("metadata_merge_failed", err.Error()).WithResource(addressString(addr))
			}
			if err := st.Write(storePath, merged); err != nil {
				return err
			}
			fm, _, splitErr := metadata.Split(merged)
			payload := map[string]any{
				"name":            addr.Feature,
				"path":            reportedLocation(centralLocationBase, storePath),
				"document_status": string(*opts.DocumentStatus),
			}
			if addr.Document != "" {
				payload["document"] = addr.Document
			}
			if splitErr == nil && fm != nil && !fm.ClosedDate.IsZero() {
				payload["closed_date"] = fm.ClosedDate.Format("2006-01-02")
			}
			return output.Write(cmd.OutOrStdout(), payload, "")
		},
	}
	setDocumentStatus.Flags().StringVar(&setDocumentStatusFlag, "document-status", "", "Document status to apply: one of "+documentStatusValues())
	_ = setDocumentStatus.MarkFlagRequired("document-status")

	fileCmd.AddCommand(write, read, del, list, setDocumentStatus)
	return fileCmd
}
