-- Run only when the PostgreSQL volume is first initialized. psql quotes the
-- file content as a SQL literal; the password is not a command-line argument.
\set app_password `cat /run/secrets/db_app_password`
CREATE ROLE kubecompass_app LOGIN PASSWORD :'app_password'
  NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT CONNECT ON DATABASE kubecompass TO kubecompass_app;
GRANT USAGE ON SCHEMA public TO kubecompass_app;
