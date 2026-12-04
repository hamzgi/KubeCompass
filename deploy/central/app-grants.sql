-- Run after each migration as the schema owner. Keep grants explicit: the
-- application must not be able to alter the schema or migration history.
BEGIN;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM kubecompass_app;
GRANT SELECT, INSERT ON users, identities, workspaces, memberships TO kubecompass_app;
-- SELECT ... FOR UPDATE requires UPDATE privilege on the locked table.
GRANT SELECT, INSERT, UPDATE ON clusters TO kubecompass_app;
GRANT SELECT, INSERT, DELETE ON oauth_login_attempts, user_sessions TO kubecompass_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_registration_tokens, agents,
  agent_cluster_summaries, agent_cluster_documents TO kubecompass_app;
COMMIT;
