# Restore drill

Run this monthly. It proves a backup is restorable instead of assuming it.

## Drill

1. Take a fresh backup and confirm it copied off-site:

   ```bash
   deploy/scripts/backup.sh
   ls -l backups/<timestamp>/
   cat backups/<timestamp>/manifest.txt
   ```

2. Restore it into scratch resources:

   ```bash
   deploy/scripts/restore.sh backups/<timestamp>
   ```

3. Pass criteria:

   | Check | Pass |
   |---|---|
   | `SHA256SUMS` verification | all files OK |
   | Row counts vs `manifest.txt` | every table matches |
   | Sample image | at least one file in `media.restore/` decodes as JPEG |
   | Smoke test | `SMOKE PASS` against a scratch instance pointing at the restored DB and media |

4. Record the date, backup name, row-count result, and smoke result at the
   bottom of this file.

## Why

Backups that have never been restored are a hypothesis. The drill turns them
into evidence, and it exercises the ownership fix in `restore.sh` — restoring
`media/` as the wrong user means uploads fail with permission denied even
though the data is intact.

## Drill log

- YYYY-MM-DD — backup `<timestamp>` — counts OK — smoke OK — notes:
