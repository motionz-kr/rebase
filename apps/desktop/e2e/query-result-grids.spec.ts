import { randomBytes } from 'node:crypto';
import { test, expect } from './fixtures';
import { connectMySql, typeQuery } from './helpers';
import { MYSQL, isPortOpen } from './dbProbe';
import { withConn } from './db';

test('MySQL keeps prepared results and every procedure grid without re-executing', async ({ firstWindow: win }, testInfo) => {
  test.setTimeout(90_000);
  test.skip(!process.env.E2E_MYSQL_PORT || !await isPortOpen(MYSQL.host, MYSQL.port), 'a dedicated local MySQL E2E server is required');

  const procedure = `e2e_result_grids_${randomBytes(6).toString('hex')}`;
  await withConn((connection) => connection.query(`CREATE PROCEDURE ${procedure}(IN fail_last BOOLEAN) BEGIN
    WITH RECURSIVE sequence(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM sequence WHERE n < 40)
    SELECT a.n * 100 + b.n AS preview_number FROM sequence a CROSS JOIN sequence b ORDER BY preview_number;
    SELECT 'second table' AS detail, 9 AS score;
    SELECT 1 AS empty_header WHERE 1 = 0;
    IF fail_last THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'expected grid test failure'; END IF;
  END`));

  try {
    await connectMySql(win, 'E2E result grids');
    await win.getByTestId('query-mode-write').click();
    const run = async (sql: string) => {
      await typeQuery(win, sql);
      await win.locator('.editor-toolbar .btn-primary').click();
    };
    const results = win.locator('.results');
    const chips = results.locator('.result-chip');
    const cells = results.locator('.grid-body .grid-cell');

    await run("PREPARE e2e_grid FROM 'SELECT 42 AS answer'");
    await expect(results.locator('.alert')).toHaveText('Statement executed.');
    await run('EXECUTE e2e_grid');
    await expect(cells).toHaveText(['42']);

    await run(`CALL ${procedure}(FALSE)`);
    await expect(chips).toHaveCount(3);
    await expect(chips.first()).toHaveAttribute('aria-pressed', 'true');
    await expect(results.locator('.trunc-bar')).toHaveText('Showing first 1,000 rows (capped at 1,000).');
    await chips.nth(1).click();
    await expect(cells).toHaveText(['second table', '9']);
    await expect(results.locator('.trunc-bar')).toHaveCount(0);
    await win.screenshot({ path: testInfo.outputPath('mysql-result-grids.png') });
    await chips.nth(2).click();
    await expect(results.getByText('empty_header', { exact: true })).toBeVisible();
    await expect(results.locator('.grid-empty')).toHaveText('No rows.');

    await run(`CALL ${procedure}(FALSE); SET @e2e_grid_status = 1;`);
    await expect(chips).toHaveCount(4);
    await expect(chips.first()).toHaveAttribute('aria-pressed', 'true');
    await expect(win.getByTestId('run-summary')).toHaveText('2개 문장 · 조회 1,001행');
    await chips.last().click();
    await expect(results.locator('.alert')).toHaveText('Statement executed.');

    await run(`CALL ${procedure}(TRUE)`);
    await expect(chips).toHaveCount(4);
    await expect(chips.last()).toHaveAttribute('aria-pressed', 'true');
    await expect(results.locator('.alert.error')).toContainText('expected grid test failure');
    await chips.nth(1).click();
    await expect(cells).toHaveText(['second table', '9']);
  } finally {
    await withConn((connection) => connection.query(`DROP PROCEDURE ${procedure}`));
  }
});
