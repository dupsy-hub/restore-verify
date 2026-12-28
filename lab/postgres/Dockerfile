# PostgreSQL with pgBackRest, which must run next to the database's files.
# Used for the live database and for the throwaway restores.
FROM postgres:18.7-trixie

# The official image already trusts PostgreSQL's own package server.
RUN apt-get update \
 && apt-get install -y --no-install-recommends pgbackrest=2.60.2-1.pgdg13+1 \
 && rm -rf /var/lib/apt/lists/* \
 && install -d -o postgres -g postgres -m 750 /var/log/pgbackrest /var/lib/pgbackrest

COPY pgbackrest.conf /etc/pgbackrest/pgbackrest.conf
