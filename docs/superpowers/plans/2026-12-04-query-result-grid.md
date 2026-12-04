# Keep SQL console results visible

The console can lose result rows when the engine routes dynamic SQL through `ExecContext`. The shared scanner reads a single result set, and scripts can default to a completion message even after a result grid was returned.

1. Add regressions for dynamic SQL result delivery and selecting a grid after an execution with trailing commands.
2. Preserve affected-row counts for plain DML and stream result sets from the dedicated query session in execution order. Keep the preview row limit for each grid and preserve SQL execution and permission checks.
3. Display each returned grid in the existing result strip. Open the first grid of the latest result-producing statement by default and keep failures visible. Show a plain completion message for commands without an affected-row count.
4. Verify the desktop flow with disposable SQLite and local database fixtures, including a MySQL procedure that returns multiple grids.

The existing `feature/query-result-grid` worktree and the user request define the change. Rebase has no repository rule requiring a new Jira ticket.
