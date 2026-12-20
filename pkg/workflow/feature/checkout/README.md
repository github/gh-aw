# Checkout ownership

`Resolve` keeps main workflow declarations before imports. Validation and
trust checks need each declaration, so decoding does not collapse duplicates.
The compiler applies applicable GitHub App fallbacks and derives missing
cross-repository paths on compile-local entries before calling `Merge`.

`Merge` groups by repository, path, wiki and repository-list mode. For example,
once `example/content` gets the path `content`, an import with that explicit
path can extend its history without replacing the first ref or credentials.
The first occurrence sets the position used by token steps, manifests and
replay. A regular root takes precedence over a wiki root regardless of order.

Use `Merged.Default()` for the default override and `Merged.Workspace()` for
the current repository, its path and the last external root. These can differ:
an explicit current checkout at `./src` still selects `src` when the default
step is skipped, while an external checkout at `.` replaces the root.

The compiler still decides which steps to emit, how to mint and
retain credentials, and which revisions to replay for each job.
