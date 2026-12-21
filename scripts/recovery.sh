#!/usr/bin/env bash
# Run from the repository root. Server mode uses only disposable CI containers.
set -euo pipefail
export GOWORK=off
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
drivers=(flatfile sqlite)
if [[ ${1:-} == --servers ]]; then
    : "${PG_CONTAINER:?}" "${MYSQL_CONTAINER:?}" "${MARIA_CONTAINER:?}"
    drivers+=(postgres mysql mariadb)
fi

# Every database has a fresh name. Never drop or overwrite an existing site.
create_db() {
    case "$driver" in
        postgres) docker exec "$PG_CONTAINER" createdb -U postgres "$1" ;;
        mysql|mariadb) docker exec "$container" "$client" -uroot -e "CREATE DATABASE $1 CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci" ;;
    esac
}

phase() {
    SKRIVERI_RECOVERY_PHASE=$1 SKRIVERI_RECOVERY_ROOT="$root" SKRIVERI_RECOVERY_DATABASE="$database" \
        "$2" -test.v -test.run '^TestRecoveryFixture$' | tee "$tmp/log"
    grep -Fq "recovery phase $1 passed" "$tmp/log"
}

go test -c -o "$tmp/candidate" .
for zone in UTC America/Los_Angeles; do
    TZ=$zone "$tmp/candidate" -test.run '^Test(AFormTakesAsManySubmissionsAsItsLimitPerPeriod|ADateBoundedByTodayUsesTheApplicationsClock|WorkingCopySchedule|AFormClosesAtItsCloseDate)$'
done
for version in v0.12.0 v0.13.0 v1.0.0-rc.1 v1.0.0-rc.2 v1.0.0-rc.3; do
    src="$tmp/$version"
    mkdir "$src"
    git archive "$version" | tar -x -C "$src"
    cp recovery_fixture_test.go "$src/"
    (cd "$src" && go test -c -o "$tmp/baseline" .)
    for TZ in UTC America/Los_Angeles; do
        export TZ
        for driver in "${drivers[@]}"; do
            echo "Testing $version on $driver in $TZ"
            run=$(mktemp -d "$tmp/site.XXXXXXXX")
            root=$run/source
            mkdir "$root"
            name="drill_${RANDOM}_${RANDOM}"
            database=$driver
            case "$driver" in
                postgres) url=postgres://postgres@127.0.0.1:5432 ;;
                mysql) url=mysql://root@127.0.0.1:3306; container=$MYSQL_CONTAINER; client=mysql; dump=mysqldump ;;
                mariadb) url=mariadb://root@127.0.0.1:3307; container=$MARIA_CONTAINER; client=mariadb; dump=mariadb-dump ;;
            esac
            if [[ $driver != flatfile && $driver != sqlite ]]; then
                create_db "$name"
                database="$url/$name"
            fi
            (cd "$src" && phase seed "$tmp/baseline")
            # Processes have exited, including the SQLite writer. Snapshot hidden
            # directories and any journal files together with private storage.
            tar -C "$root" -cf "$run/site.tar" .
            cp "$tmp/baseline" "$run/release"
            case "$driver" in
                postgres) docker exec "$PG_CONTAINER" pg_dump -U postgres "$name" > "$run/db.sql" ;;
                mysql|mariadb) docker exec "$container" "$dump" -uroot --single-transaction "$name" > "$run/db.sql" ;;
            esac
            phase upgrade "$tmp/candidate"
            phase reopen "$tmp/candidate"
            start=$(date +%s)
            root=$run/restore
            mkdir "$root"
            tar -C "$root" -xf "$run/site.tar"
            if [[ -f $run/db.sql ]]; then
                name=${name}_restored
                create_db "$name"
                database="$url/$name"
                if [[ $driver == postgres ]]; then
                    docker exec -i "$PG_CONTAINER" psql -X -v ON_ERROR_STOP=1 -U postgres "$name" < "$run/db.sql"
                else
                    docker exec -i "$container" "$client" -uroot "$name" < "$run/db.sql"
                fi
            fi
            phase verify "$run/release"
            echo "Restored $version on $driver in $TZ in $(( $(date +%s) - start )) seconds"
            phase upgrade "$tmp/candidate"
            phase reopen "$tmp/candidate"
            rm -rf "$run"
        done
    done
done
