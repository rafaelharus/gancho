# gancho

Go Automated Native Change Hook Operator

A lightweight MySQL migration CLI tool for Go projects.

## Installation

```sh
go install github.com/rafaelharus/gancho@latest
```

Or build locally:

```sh
make install-local
```

## Configuration

| Environment Variable | Flag        | Description                                 | Default               |
|----------------------|-------------|---------------------------------------------|-----------------------|
| `MYSQL_DSN`          | `--dsn`     | MySQL DSN (`user:pass@tcp(host:port)/db`)   | **required**          |
| `MIGRATIONS_DIR`     | `--dir`     | Directory containing migration files        | `./data/migrations`   |
| `DB_SSL_SERVER_CA`   | `--ssl-ca`  | Path to SSL CA certificate                  | -                     |
| `DB_SSL_CLIENT_CERT` | `--ssl-cert`| Path to SSL client certificate              | -                     |
| `DB_SSL_CLIENT_KEY`  | `--ssl-key` | Path to SSL client key                      | -                     |

> **Tip:** In Kubernetes, inject `MYSQL_DSN` from a Secret and SSL paths from mounted volumes.

## Migration File Format

Migration files live in `./data/migrations/` (configurable) and follow the naming convention:

```
{YYYYMMDDHHmmss}_{name}.up.sql
{YYYYMMDDHHmmss}_{name}.down.sql
```

Example:
```
data/migrations/
  20250601120000_create_users.up.sql
  20250601120000_create_users.down.sql
  20250602090000_add_email_index.up.sql
  20250602090000_add_email_index.down.sql
```

Each `.up.sql` file may contain multiple SQL statements separated by `;`.

## Commands

### `migrate new <name>`

Create a new timestamped migration file pair.

```sh
migrate new create_users
migrate new "add email to users"
```

Creates:
```
data/migrations/20250603145236_create_users.up.sql
data/migrations/20250603145236_create_users.down.sql
```

---

### `migrate status`

Show all migrations with their current status.

```
VERSION         NAME                  STATUS        APPLIED AT
--------------------------------------------------------------------------------
20250101000001  create_schema         ✅ applied    2025-01-15 10:00:00
20250327000001  add_pool_name_column  ✅ applied    2025-03-27 12:00:00
20250601120000  create_users          ⏳ pending    -
```

---

### `migrate up [N]`

Apply pending migrations. Optionally pass `N` to apply only the next N.

```sh
migrate up       # apply all pending
migrate up 1     # apply only the next pending
```

---

### `migrate down [N]`

Roll back applied migrations in reverse order. Defaults to 1.

```sh
migrate down     # roll back the last applied migration
migrate down 3   # roll back the last 3
```

> **Note:** Rollbacks are best-effort. Destructive DDL operations may not be safely reversible.

---

### `migrate validate`

Validate migration files and database state. Checks for:

- ❌ Dirty state (failed migrations blocking apply/rollback)
- ❌ Out-of-order pending migrations
- ⚠️  Missing `.down.sql` files
- ⚠️  Checksum mismatches (file modified after apply)
- ⚠️  Orphan DB records with no file on disk

---

### `migrate mark-applied <version>`

Mark a migration as applied **without executing its SQL**. Use this to baseline
migrations that were already applied manually.

```sh
migrate mark-applied 20250327000001
```

## Database Tracking Table

The tool creates a `schema_migrations` table automatically:

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
    id            BIGINT       NOT NULL AUTO_INCREMENT,
    version       VARCHAR(20)  NOT NULL,
    name          VARCHAR(255) NOT NULL,
    state         VARCHAR(20)  NOT NULL DEFAULT 'applied',  -- 'applied' | 'failed'
    applied_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    checksum_up   VARCHAR(64)  NOT NULL,
    checksum_down VARCHAR(64)  NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uq_version (version)
);
```

### Dirty State

If a migration fails mid-execution, it remains in the database with `state = 'failed'`.
All subsequent `up` and `down` commands will refuse to run until the dirty state is resolved.

To investigate: `migrate validate`
To resolve: fix the issue manually in the database, then update the row's state or delete it.

## Safety Features

- **Advisory lock** (`GET_LOCK`): prevents concurrent migrations in multi-pod Kubernetes deployments
- **Dirty state tracking**: detects and blocks on partially applied migrations
- **Out-of-order detection**: rejects pending migrations older than the latest applied version
- **Checksum validation**: detects when migration files are modified after being applied
- **Retry on connect**: retries DB connection 3 times with 2s delay (K8s startup race)
- **Multi-statement SQL**: supports migration files with multiple `;`-separated statements

## Integration Example (Makefile)

```makefile
MIGRATE_BIN := gancho

.PHONY: migrate-install migrate-new migrate-status migrate-up migrate-down migrate-validate

migrate-install:
	go install github.com/rafaelharus/gancho@latest

migrate-new:
	@test -n "$(NAME)" || (echo "Usage: make migrate-new NAME=<name>" && exit 1)
	$(MIGRATE_BIN) new $(NAME)

migrate-status:
	$(MIGRATE_BIN) status

migrate-up:
	$(MIGRATE_BIN) up

migrate-down:
	$(MIGRATE_BIN) down

migrate-validate:
	$(MIGRATE_BIN) validate
```

## Kubernetes Job Example

Run migrations before deploying a new version:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: db-migrate
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: your-app-image:latest
          command: ["gancho", "up"]
          env:
            - name: MYSQL_DSN
              valueFrom:
                secretKeyRef:
                  name: my-api-secret
                  key: MYSQL_DSN
            - name: MIGRATIONS_DIR
              value: /app/data/migrations
```
