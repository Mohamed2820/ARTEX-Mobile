-- ARTEX-Mobile · 0003_grants_and_owner
-- 1) The creator of a project becomes its owner automatically.
-- 2) Explicit table grants for the Data API: the project was created with
--    "grant API access automatically" off for pre-existing tables, so the
--    authenticated role needs its privileges spelled out. RLS still decides
--    which rows are visible.

create or replace function public.add_project_owner() returns trigger
language plpgsql security definer set search_path = public as $$
begin
  if new.created_by is not null then
    insert into public.project_members (project_id, user_id, role)
    values (new.id, new.created_by, 'owner')
    on conflict (project_id, user_id) do nothing;
  end if;
  return new;
end;
$$;

drop trigger if exists projects_add_owner on public.projects;
create trigger projects_add_owner after insert on public.projects
  for each row execute function public.add_project_owner();

grant usage on schema public to anon, authenticated;

grant select, insert, update, delete on public.projects        to authenticated;
grant select, insert, update, delete on public.project_members to authenticated;
grant select, insert, update, delete on public.threads         to authenticated;
grant select, insert, update, delete on public.messages        to authenticated;
grant select, insert, update, delete on public.memory_entries  to authenticated;
grant select, insert, update, delete on public.tasks           to authenticated;
grant select, insert, update, delete on public.task_events     to authenticated;
grant select, insert, update, delete on public.checkpoints     to authenticated;
grant select, insert, update, delete on public.artifacts       to authenticated;
grant select                          on public.agents          to authenticated;

grant usage, select on all sequences in schema public to authenticated;

-- The web app needs to know which worker is alive without exposing secrets.
create or replace view public.remo_agents as
  select id, name, host, last_seen_at,
         (last_seen_at > now() - interval '5 minutes') as online
  from public.agents;

grant select on public.remo_agents to authenticated;
