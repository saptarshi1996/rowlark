#!/bin/sh
# Fills the MySQL, MySQL 9 and MariaDB test servers (docker compose up -d --wait)
# with sample tables to try the app on: users (2,000 rows), orders, a table
# without a primary key, and a view. Safe to run again.
set -eu
cd "$(dirname "$0")/.."
for server in mysql8 mysql9 mariadb; do
  # MYSQL_PWD keeps the password off the command line, which the client warns about.
  # MariaDB 11 has no `mysql` command.
  client=mysql
  [ "$server" = mariadb ] && client=mariadb
  docker exec -i -e MYSQL_PWD=rowlark "rowlark-$server-1" "$client" -urowlark rowlark_test < docker/seed-mysql.sql
  echo "seeded $server"
done
