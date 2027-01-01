package tui

// optKind is the interaction type of one options-form row.
type optKind int

const (
	optInfo optKind = iota // non-editable information row
	optBool                // toggle with enter/space
	optEnum                // cycle through values with enter/space/left/right
	optText                // edit with a text input
	optDir                 // pick a directory with the file browser
	optFile                // pick a file with the file browser
)

// optField is one row of the wizard options form. Explanations are derived
// from the pg_dump / pg_restore man pages. The current value is resolved by
// the model via optDisplayValue, keyed by f.key.
type optField struct {
	key     string
	label   string
	explain string
	kind    optKind
}

// buildBackupOpts returns the options form rows for a backup. Defaults:
// compression "default", all booleans false, output directory = backup dir,
// file name from the naming template.
func buildBackupOpts() []optField {
	return []optField{
		{
			key:     "bkFormat",
			label:   "Format",
			explain: "Custom format (pg_dump -F c): a single file that pg_restore can restore selectively and in parallel. Recommended for most cases.",
			kind:    optInfo,
		},
		{
			key:     "bkDir",
			label:   "Output directory",
			explain: "Directory the dump file is written to (pg_dump -f). Press enter to browse your filesystem like a file manager.",
			kind:    optDir,
		},
		{
			key:     "bkFile",
			label:   "File name",
			explain: "Name of the dump file. The default is generated from the naming template below; you can also type any name here.",
			kind:    optText,
		},
		{
			key:     "bkTemplate",
			label:   "Name template",
			explain: "Template for the default file name, saved per database. Tokens: {db} {date} {time} {datetime} {seq}. {seq} is a counter that auto-increments after each successful backup.",
			kind:    optText,
		},
		{
			key:     "bkCompression",
			label:   "Compression",
			explain: "pg_dump -Z: compression level from 0 (none) to 9 (maximum). \"default\" lets pg_dump choose a moderate level. Higher levels produce smaller files but slower backups.",
			kind:    optEnum,
		},
		{
			key:     "bkSchemaOnly",
			label:   "Schema only",
			explain: "pg_dump --schema-only: dump only the schema (tables, views, indexes, ...), without any table data.",
			kind:    optBool,
		},
		{
			key:     "bkDataOnly",
			label:   "Data only",
			explain: "pg_dump --data-only: dump only the table data, without schema definitions.",
			kind:    optBool,
		},
		{
			key:     "bkNoOwner",
			label:   "No owner",
			explain: "pg_dump --no-owner: omit commands that set object ownership from the dump. Useful when restoring into a different environment.",
			kind:    optBool,
		},
		{
			key:     "bkNoPrivileges",
			label:   "No privileges",
			explain: "pg_dump --no-acl: omit access privileges (GRANT/REVOKE) from the dump.",
			kind:    optBool,
		},
	}
}

// buildRestoreOpts returns the options form rows for a restore. Defaults:
// single-transaction on, no-owner on, no-privileges on, everything else off.
// targetExists reports whether the target database already exists on the
// server (it selects the target-mode row variant).
func buildRestoreOpts(targetExists bool) []optField {
	modeRow := optField{
		key:     "rsMode",
		label:   "Target mode",
		explain: "How the target database is prepared. \"into existing\": restore on top of the current database. \"drop & recreate first\": DANGER — runs DROP DATABASE + CREATE DATABASE first; all current data in that database is permanently lost.",
		kind:    optEnum,
	}
	if !targetExists {
		modeRow = optField{
			key:     "rsMode",
			label:   "Target mode",
			explain: "The target database does not exist yet and will be created before the restore (CREATE DATABASE).",
			kind:    optInfo,
		}
	}
	return []optField{
		{
			key:     "rsDump",
			label:   "Dump file",
			explain: "The backup file to restore (pg_restore). Press enter to browse your filesystem like a file manager.",
			kind:    optFile,
		},
		{
			key:     "rsTarget",
			label:   "Target database",
			explain: "The database on the selected server that the dump is restored into. Go back a step to choose a different target.",
			kind:    optInfo,
		},
		modeRow,
		{
			key:     "rsClean",
			label:   "Clean",
			explain: "pg_restore --clean: drop existing database objects before recreating them. Use when restoring over a database that already contains objects.",
			kind:    optBool,
		},
		{
			key:     "rsIfExists",
			label:   "If exists",
			explain: "pg_restore --if-exists: together with --clean, do not report an error when an object to be dropped does not exist.",
			kind:    optBool,
		},
		{
			key:     "rsSingleTx",
			label:   "Single transaction",
			explain: "pg_restore --single-transaction: wrap the entire restore in one transaction — all or nothing. Recommended; disable only if the dump contains commands that cannot run inside a transaction.",
			kind:    optBool,
		},
		{
			key:     "rsExitOnError",
			label:   "Exit on error",
			explain: "pg_restore --exit-on-error: stop at the first error instead of continuing. Off by default: pgflower reports remaining errors as warnings.",
			kind:    optBool,
		},
		{
			key:     "rsNoOwner",
			label:   "No owner",
			explain: "pg_restore --no-owner: skip ownership commands. Recommended when restoring into a different environment or with a different user.",
			kind:    optBool,
		},
		{
			key:     "rsNoPrivileges",
			label:   "No privileges",
			explain: "pg_restore --no-acl: skip access privileges (GRANT/REVOKE). Recommended when restoring into a different environment.",
			kind:    optBool,
		},
		{
			key:     "rsJobs",
			label:   "Parallel jobs",
			explain: "pg_restore -j: number of parallel restore jobs. Speeds up large restores. \"default\" restores with a single job.",
			kind:    optEnum,
		},
	}
}
