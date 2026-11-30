-- ARTEX-Mobile · 0007_connectors  (the "vault")
-- A connector is a NAME for an account/service ARTEX may act on. It stores no
-- secret: only secret_ref, the name of a Codespaces secret (env var) on ريمو.
-- Every use of a connector needs a fresh, single-use approval from its owner,
-- shown with the exact action. Everything is written to an audit log.

create table if not exists public.connectors (
  id         uuid primary key default gen_random_uuid(),
  owner_id   uuid not null default auth.uid() references auth.users (id) on delete cascade,
  name       text not null check (length(name) between 1 and 60),
  provider   text not null default '' check (length(provider) <= 60),
  secret_ref text not null check (secret_ref ~ '^CONNECTOR_[A-Z0-9_]{1,56}$'),
  scopes     text[] not null default '{}',
  enabled    boolean not null default true,
  created_at timestamptz not null default now(),
  unique (owner_id, name)
);

create table if not exists public.connector_requests (
  id           uuid primary key default gen_random_uuid(),
  connector_id uuid not null references public.connectors (id) on delete cascade,
  task_id      uuid references public.tasks (id) on delete set null,
  action       text not null check (length(action) <= 500),
  status       text not null default 'pending'
               check (status in ('pending', 'approved', 'denied', 'expired', 'used')),
  expires_at   timestamptz not null default now() + interval '10 minutes',
  decided_at   timestamptz,
  created_at   timestamptz not null default now()
);
create index if not exists connector_requests_pending_idx
  on public.connector_requests (connector_id) where status = 'pending';

create table if not exists public.connector_audit (
  id           bigserial primary key,
  connector_id uuid references public.connectors (id) on delete set null,
  request_id   uuid references public.connector_requests (id) on delete set null,
  owner_id     uuid not null,
  event        text not null,
  detail       text not null default '',
  at           timestamptz not null default now()
);

alter table public.connectors         enable row level security;
alter table public.connector_requests enable row level security;
alter table public.connector_audit    enable row level security;

create policy connectors_owner on public.connectors for all
  using (owner_id = auth.uid()) with check (owner_id = auth.uid());

create policy requests_select on public.connector_requests for select
  using (exists (select 1 from public.connectors c where c.id = connector_id and c.owner_id = auth.uid()));
-- the owner may only move a still-pending, unexpired request to approved/denied
create policy requests_decide on public.connector_requests for update
  using (status = 'pending' and expires_at > now()
         and exists (select 1 from public.connectors c where c.id = connector_id and c.owner_id = auth.uid()))
  with check (status in ('approved', 'denied'));

create policy audit_select on public.connector_audit for select using (owner_id = auth.uid());

grant select, insert, update, delete on public.connectors to authenticated;
grant select on public.connector_requests to authenticated;
grant update (status) on public.connector_requests to authenticated;
grant select on public.connector_audit to authenticated;
grant usage, select on all sequences in schema public to authenticated;

create or replace function public.stamp_decision() returns trigger
language plpgsql security definer set search_path = public as $$
begin
  if new.status in ('approved', 'denied') and old.status = 'pending' then
    new.decided_at = now();
    insert into public.connector_audit (connector_id, request_id, owner_id, event, detail)
    select c.id, new.id, c.owner_id, new.status, new.action
      from public.connectors c where c.id = new.connector_id;
  end if;
  return new;
end;
$$;
drop trigger if exists requests_stamp on public.connector_requests;
create trigger requests_stamp before update on public.connector_requests
  for each row execute function public.stamp_decision();

do $$ begin
  alter publication supabase_realtime add table public.connector_requests;
exception when duplicate_object then null; end $$;

-- ------------------------------------------------------------ worker RPCs
-- Asks for approval. Refuses unless the connector is enabled, belongs to the
-- creator of the task, and the task exists.
create or replace function public.request_connector_use(p_task uuid, p_connector_name text, p_action text)
returns uuid
language plpgsql security definer set search_path = public as $$
declare
  v_task public.tasks;
  v_conn public.connectors;
  v_id uuid;
begin
  select * into v_task from public.tasks where id = p_task;
  if v_task.id is null then raise exception 'task not found'; end if;
  select * into v_conn from public.connectors
   where owner_id = v_task.created_by and name = p_connector_name and enabled;
  if v_conn.id is null then raise exception 'connector not found or disabled'; end if;

  insert into public.connector_requests (connector_id, task_id, action)
  values (v_conn.id, p_task, left(p_action, 500)) returning id into v_id;
  insert into public.connector_audit (connector_id, request_id, owner_id, event, detail)
  values (v_conn.id, v_id, v_conn.owner_id, 'requested', left(p_action, 500));
  return v_id;
end;
$$;

create or replace function public.connector_request_status(p_id uuid) returns text
language sql security definer set search_path = public as $$
  select case when r.status in ('pending', 'approved') and r.expires_at <= now() then 'expired' else r.status end
    from public.connector_requests r where r.id = p_id;
$$;

-- Single use: returns secret_ref once for an approved, unexpired request.
create or replace function public.consume_connector_request(p_id uuid) returns text
language plpgsql security definer set search_path = public as $$
declare
  v_ref text;
  v_conn uuid;
  v_owner uuid;
begin
  update public.connector_requests r set status = 'used'
   where r.id = p_id and r.status = 'approved' and r.expires_at > now()
  returning r.connector_id into v_conn;
  if v_conn is null then return null; end if;
  select c.secret_ref, c.owner_id into v_ref, v_owner from public.connectors c where c.id = v_conn and c.enabled;
  if v_ref is null then return null; end if;
  insert into public.connector_audit (connector_id, request_id, owner_id, event, detail)
  values (v_conn, p_id, v_owner, 'used', '');
  return v_ref;
end;
$$;

revoke all on function public.request_connector_use(uuid, text, text)  from public, anon, authenticated;
revoke all on function public.connector_request_status(uuid)           from public, anon, authenticated;
revoke all on function public.consume_connector_request(uuid)          from public, anon, authenticated;
grant execute on function public.request_connector_use(uuid, text, text) to service_role;
grant execute on function public.connector_request_status(uuid)          to service_role;
grant execute on function public.consume_connector_request(uuid)         to service_role;
