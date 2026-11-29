-- ARTEX-Mobile · 0005_hardening
-- Findings from the security review (see docs/SECURITY-REVIEW.md):
--  * viewers could update projects, create tasks, write memory and threads
--  * a user could insert assistant/system/tool messages
--  * users could delete or rewrite task evidence (events, checkpoints)
--  * a task cancel could rewrite any column of the task (payload, lease...)
--  * no size limits on task payloads

create or replace function public.is_project_editor(p_project uuid) returns boolean
language sql stable security definer set search_path = public as $$
  select exists (
    select 1 from public.project_members m
    where m.project_id = p_project and m.user_id = auth.uid()
      and m.role in ('owner', 'editor')
  );
$$;

-- projects: only owner/editor can edit
drop policy if exists projects_update on public.projects;
create policy projects_update on public.projects for update
  using (public.is_project_editor(id))
  with check (public.is_project_editor(id));

-- threads / memory: read for members, write for editors
drop policy if exists threads_all on public.threads;
create policy threads_select on public.threads for select
  using (public.is_project_member(project_id));
create policy threads_write on public.threads for all
  using (public.is_project_editor(project_id))
  with check (public.is_project_editor(project_id));

drop policy if exists memory_all on public.memory_entries;
create policy memory_select on public.memory_entries for select
  using (public.is_project_member(project_id));
create policy memory_write on public.memory_entries for all
  using (public.is_project_editor(project_id))
  with check (public.is_project_editor(project_id));

-- messages: members read; editors may add USER messages only
drop policy if exists messages_all on public.messages;
create policy messages_select on public.messages for select
  using (exists (select 1 from public.threads t
                 where t.id = thread_id and public.is_project_member(t.project_id)));
create policy messages_insert on public.messages for insert
  with check (role = 'user'
              and length(content) <= 20000
              and exists (select 1 from public.threads t
                          where t.id = thread_id and public.is_project_editor(t.project_id)));

-- tasks: editors create, with size limits
drop policy if exists tasks_insert on public.tasks;
create policy tasks_insert on public.tasks for insert
  with check (public.is_project_editor(project_id)
              and created_by = auth.uid()
              and status = 'queued'
              and attempts = 0
              and lease_owner is null
              and pg_column_size(payload) <= 65536
              and length(title) <= 200
              and length(goal) <= 5000);
drop policy if exists tasks_cancel on public.tasks;
create policy tasks_cancel on public.tasks for update
  using (public.is_project_editor(project_id) and status in ('queued', 'claimed', 'running'))
  with check (status = 'canceled');

-- column/command privileges: evidence is append-only for the web app
revoke insert, update, delete on public.task_events  from authenticated;
revoke insert, update, delete on public.checkpoints  from authenticated;
revoke insert, update, delete on public.artifacts    from authenticated;
revoke insert, update, delete on public.project_members from authenticated;
revoke delete on public.tasks from authenticated;
revoke update on public.tasks from authenticated;
grant  update (status) on public.tasks to authenticated;
revoke update on public.messages from authenticated;
revoke delete on public.messages from authenticated;
