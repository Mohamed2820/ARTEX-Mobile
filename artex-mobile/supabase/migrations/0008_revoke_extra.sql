-- ARTEX-Mobile · 0008_revoke_extra
-- Supabase grants every privilege on new tables to anon/authenticated by
-- default. RLS covers row access, but TRUNCATE/REFERENCES/TRIGGER are not
-- row-level, and the app never needs anon access to our tables.

revoke all on all tables in schema public from anon;
revoke truncate, references, trigger on all tables in schema public from authenticated;
alter default privileges in schema public revoke all on tables from anon;
