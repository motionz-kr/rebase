package sqlite

var MCPReadTimeoutMigration = Migration{
	Version: 22, Name: "add_mcp_read_timeout",
	SQL:      `ALTER TABLE connection_profiles ADD COLUMN mcp_read_timeout_seconds INTEGER CHECK (mcp_read_timeout_seconds BETWEEN 1 AND 2147483);`,
	Checksum: "profile-mcp-read-timeout-v1",
}
