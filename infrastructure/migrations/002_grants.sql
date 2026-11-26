DO $migration$
DECLARE service text;
BEGIN
 FOREACH service IN ARRAY ARRAY['identity','catalog','inventory','orders','payments','notifications'] LOOP
  IF EXISTS (SELECT FROM pg_roles WHERE rolname=service) THEN
   EXECUTE format('GRANT USAGE ON SCHEMA %I TO %I', service, service);
   EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %I TO %I', service, service);
   EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO %I', service, service);
   EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %I', service, service);
   EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT USAGE, SELECT ON SEQUENCES TO %I', service, service);
  END IF;
 END LOOP;
END
$migration$;
