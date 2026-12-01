-- Run against a disposable database after applying 0001. All test data rolls back.
BEGIN;

INSERT INTO users(id, display_name) VALUES
 ('00000000-0000-0000-0000-000000000001', 'user-a'),
 ('00000000-0000-0000-0000-000000000002', 'user-b');
INSERT INTO workspaces(id, name) VALUES
 ('10000000-0000-0000-0000-000000000001', 'workspace-a'),
 ('10000000-0000-0000-0000-000000000002', 'workspace-b');
INSERT INTO memberships(workspace_id, user_id, role) VALUES
 ('10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'owner');
INSERT INTO identities(id, user_id, provider, provider_subject) VALUES
 ('20000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'google', 'subject-1');
INSERT INTO clusters(id, workspace_id, name) VALUES
 ('30000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'demo'),
 ('30000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000002', 'demo');

DO $$
BEGIN
  BEGIN
    INSERT INTO identities(id, user_id, provider, provider_subject) VALUES
      ('20000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-000000000002', 'google', 'subject-1');
    RAISE EXCEPTION 'duplicate provider identity accepted';
  EXCEPTION WHEN unique_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO memberships(workspace_id, user_id, role) VALUES
      ('10000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', 'superuser');
    RAISE EXCEPTION 'invalid role accepted';
  EXCEPTION WHEN check_violation THEN NULL;
  END;
  BEGIN
    INSERT INTO clusters(id, workspace_id, name) VALUES
      ('30000000-0000-0000-0000-000000000003', '10000000-0000-0000-0000-000000000099', 'orphan');
    RAISE EXCEPTION 'orphan cluster accepted';
  EXCEPTION WHEN foreign_key_violation THEN NULL;
  END;
END $$;

ROLLBACK;
