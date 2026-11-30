-- ARTEX-Mobile · 0001_init
-- Core schema: projects, threads/messages (memory), tasks, task events,
-- checkpoints, artifacts, agents ("ريمو" workers) and project membership.
-- All timestamps are timestamptz (UTC).

create extension if not exists "pgcrypto";

-- ---------------------------------------------------------------- projects
create table if not exists public.projects (
  id          uuid primary key default gen_random_uuid(),
  name        text not null,
  description text not null default '',
  created_by  uuid references auth.users (id) on delete set null,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);

create table if not exists public.project_members (
  project_id uuid not null references public.projects (id) on delete cascade,
  user_id    uuid not null references auth.users (id) on delete cascade,
  role       text not null default 'owner' check (role in ('owner', 'editor', 'viewer')),
  created_at timestamptz not null default now(),
  primary key (project_id, user_id)
);

-- ------------------------------------------------------- threads / messages
create table if not exists public.threads (
  id         uuid primary key default gen_random_uuid(),
  project_id uuid not null references public.projects (id) on delete cascade,
  title      text not null default 'محادثة جديدة',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index if not exists threads_project_idx on public.threads (project_id, updated_at desc);

create table if not exists public.messages (
  id         uuid primary key default gen_random_uuid(),
  thread_id  uuid not null references public.threads (id) on delete cascade,
  role       text not null check (role in ('user', 'assistant', 'system', 'tool')),
  content    text not null,
  metadata   jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now()
);
create index if not exists messages_thread_idx on public.messages (thread_id, created_at);

-- ------------------------------------------------------------- long memory
create table if not exists public.memory_entries (
  id         uuid primary key default gen_random_uuid(),
  project_id uuid not null references public.projects (id) on delete cascade,
  kind       text not null default 'note',
  key        text not null,
  value      jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (project_id, kind, key)
);

-- ------------------------------------------------------------------- tasks
create type public.task_status as enum
  ('queued', 'claimed', 'running', 'succeeded', 'failed', 'canceled');

create table if not exists public.tasks (
  id               uuid primary key default gen_random_uuid(),
  project_id       uuid not null references public.projects (id) on delete cascade,
  thread_id        uuid references public.threads (id) on delete set null,
  title            text not null,
  goal             text not null default '',
  runner           text not null default 'cloud' check (runner in ('cloud', 'phone')),
  status           public.task_status not null default 'queued',
  priority         int  not null default 0,
  payload          jsonb not null default '{}'::jsonb,
  result           jsonb,
  attempts         int  not null default 0,
  max_attempts     int  not null default 3,
  lease_owner      text,
  lease_expires_at timestamptz,
  created_by       uuid references auth.users (id) on delete set null,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now(),
  started_at       timestamptz,
  finished_at      timestamptz
);
create index if not exists tasks_claim_idx
  on public.tasks (status, priority desc, created_at)
  where status in ('queued', 'claimed', 'running');
create index if not exists tasks_lease_idx on public.tasks (lease_expires_at)
  where status in ('claimed', 'running');
create index if not exists tasks_project_idx on public.tasks (project_id, created_at desc);

create table if not exists public.task_events (
  id         bigserial primary key,
  task_id    uuid not null references public.tasks (id) on delete cascade,
  seq        int  not null,
  kind       text not null check (kind in ('status', 'log', 'stdout', 'stderr', 'checkpoint', 'artifact')),
  content    text not null default '',
  data       jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now(),
  unique (task_id, seq)
);
create index if not exists task_events_task_idx on public.task_events (task_id, seq);

-- Checkpoints let a task resume after Codespaces stops: state is written
-- after every finished step, so a restarted ريمو skips what already ran.
create table if not exists public.checkpoints (
  id         uuid primary key default gen_random_uuid(),
  task_id    uuid not null references public.tasks (id) on delete cascade,
  step_no    int  not null,
  state      jsonb not null default '{}'::jsonb,
  created_at timestamptz not null default now(),
  unique (task_id, step_no)
);

create table if not exists public.artifacts (
  id           uuid primary key default gen_random_uuid(),
  task_id      uuid not null references public.tasks (id) on delete cascade,
  name         text not null,
  mime_type    text not null default 'application/octet-stream',
  byte_size    bigint not null default 0,
  storage_path text,
  created_at   timestamptz not null default now()
);

-- ------------------------------------------------------- agents ("ريمو")
create table if not exists public.agents (
  id           text primary key,
  name         text not null default 'ريمو',
  kind         text not null default 'remo',
  host         text not null default '',
  last_seen_at timestamptz not null default now(),
  meta         jsonb not null default '{}'::jsonb,
  created_at   timestamptz not null default now()
);

-- ------------------------------------------------------------ updated_at
create or replace function public.touch_updated_at() returns trigger
language plpgsql as $$
begin
  new.updated_at = now();
  return new;
end;
$$;

drop trigger if exists projects_touch on public.projects;
create trigger projects_touch before update on public.projects
  for each row execute function public.touch_updated_at();

drop trigger if exists threads_touch on public.threads;
create trigger threads_touch before update on public.threads
  for each row execute function public.touch_updated_at();

drop trigger if exists tasks_touch on public.tasks;
create trigger tasks_touch before update on public.tasks
  for each row execute function public.touch_updated_at();

drop trigger if exists memory_touch on public.memory_entries;
create trigger memory_touch before update on public.memory_entries
  for each row execute function public.touch_updated_at();

-- ------------------------------------------------------------------- RLS
alter table public.projects        enable row level security;
alter table public.project_members enable row level security;
alter table public.threads         enable row level security;
alter table public.messages        enable row level security;
alter table public.memory_entries  enable row level security;
alter table public.tasks           enable row level security;
alter table public.task_events     enable row level security;
alter table public.checkpoints     enable row level security;
alter table public.artifacts       enable row level security;
alter table public.agents          enable row level security;

-- Membership check runs as the definer so policies on project_members
-- themselves cannot recurse.
create or replace function public.is_project_member(p_project uuid) returns boolean
language sql stable security definer set search_path = public as $$
  select exists (
    select 1 from public.project_members m
    where m.project_id = p_project and m.user_id = auth.uid()
  );
$$;

drop policy if exists projects_select on public.projects;
create policy projects_select on public.projects for select
  using (public.is_project_member(id));
drop policy if exists projects_insert on public.projects;
create policy projects_insert on public.projects for insert
  with check (created_by = auth.uid());
drop policy if exists projects_update on public.projects;
create policy projects_update on public.projects for update
  using (public.is_project_member(id));

drop policy if exists members_select on public.project_members;
create policy members_select on public.project_members for select
  using (user_id = auth.uid() or public.is_project_member(project_id));

drop policy if exists threads_all on public.threads;
create policy threads_all on public.threads for all
  using (public.is_project_member(project_id))
  with check (public.is_project_member(project_id));

drop policy if exists messages_all on public.messages;
create policy messages_all on public.messages for all
  using (exists (select 1 from public.threads t where t.id = thread_id and public.is_project_member(t.project_id)))
  with check (exists (select 1 from public.threads t where t.id = thread_id and public.is_project_member(t.project_id)));

drop policy if exists memory_all on public.memory_entries;
create policy memory_all on public.memory_entries for all
  using (public.is_project_member(project_id))
  with check (public.is_project_member(project_id));

-- Users create tasks; only ريمو (service role) moves them between states.
drop policy if exists tasks_select on public.tasks;
create policy tasks_select on public.tasks for select
  using (public.is_project_member(project_id));
drop policy if exists tasks_insert on public.tasks;
create policy tasks_insert on public.tasks for insert
  with check (public.is_project_member(project_id) and created_by = auth.uid());
drop policy if exists tasks_cancel on public.tasks;
create policy tasks_cancel on public.tasks for update
  using (public.is_project_member(project_id) and status in ('queued', 'claimed', 'running'))
  with check (status = 'canceled');

drop policy if exists task_events_select on public.task_events;
create policy task_events_select on public.task_events for select
  using (exists (select 1 from public.tasks t where t.id = task_id and public.is_project_member(t.project_id)));

drop policy if exists checkpoints_select on public.checkpoints;
create policy checkpoints_select on public.checkpoints for select
  using (exists (select 1 from public.tasks t where t.id = task_id and public.is_project_member(t.project_id)));

drop policy if exists artifacts_select on public.artifacts;
create policy artifacts_select on public.artifacts for select
  using (exists (select 1 from public.tasks t where t.id = task_id and public.is_project_member(t.project_id)));

drop policy if exists agents_select on public.agents;
create policy agents_select on public.agents for select
  using (auth.role() = 'authenticated');

-- Realtime: the control web app subscribes to these two.
alter publication supabase_realtime add table public.tasks;
alter publication supabase_realtime add table public.task_events;
