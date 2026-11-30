-- ARTEX-Mobile · 0006_chat
-- Chat with memory. The web app inserts a USER message with reply_status
-- 'pending'; ريمو claims it, streams the assistant reply into a new message
-- row, extracts durable facts into memory_entries, and marks the user message
-- done. The model key lives only on ريمو (Codespaces secret), never here.

alter table public.messages
  add column if not exists reply_status text
    check (reply_status in ('pending', 'working', 'done', 'failed')),
  add column if not exists claimed_at timestamptz,
  add column if not exists user_id uuid default auth.uid();

create index if not exists messages_pending_idx
  on public.messages (created_at) where reply_status in ('pending', 'working');

drop policy if exists messages_insert on public.messages;
create policy messages_insert on public.messages for insert
  with check (role = 'user'
              and user_id = auth.uid()
              and (reply_status is null or reply_status = 'pending')
              and length(content) <= 20000
              and exists (select 1 from public.threads t
                          where t.id = thread_id and public.is_project_editor(t.project_id)));

do $$ begin
  alter publication supabase_realtime add table public.messages;
exception when duplicate_object then null; end $$;

-- ------------------------------------------------------------ worker RPCs
create or replace function public.claim_chat(p_agent_id text, p_stale_seconds int default 180)
returns setof public.messages
language plpgsql security definer set search_path = public as $$
declare
  v_msg public.messages;
begin
  select m.* into v_msg
  from public.messages m
  where m.role = 'user'
    and (m.reply_status = 'pending'
         or (m.reply_status = 'working'
             and m.claimed_at < now() - make_interval(secs => p_stale_seconds)))
  order by m.created_at
  for update skip locked
  limit 1;

  if v_msg.id is null then
    return;
  end if;

  update public.messages set reply_status = 'working', claimed_at = now()
   where id = v_msg.id
  returning * into v_msg;
  return next v_msg;
end;
$$;

-- Last N messages of the thread (oldest first) + the project's memory.
create or replace function public.chat_context(p_thread uuid, p_limit int default 30)
returns jsonb
language sql stable security definer set search_path = public as $$
  select jsonb_build_object(
    'project_id', t.project_id,
    'messages', coalesce((
      select jsonb_agg(jsonb_build_object('role', x.role, 'content', x.content) order by x.created_at)
      from (select m.role, m.content, m.created_at from public.messages m
             where m.thread_id = p_thread and m.role in ('user', 'assistant')
             order by m.created_at desc limit greatest(1, least(p_limit, 100))) x
    ), '[]'::jsonb),
    'memory', coalesce((
      select jsonb_agg(jsonb_build_object('key', e.key, 'value', e.value) order by e.updated_at desc)
      from (select * from public.memory_entries me
             where me.project_id = t.project_id order by me.updated_at desc limit 50) e
    ), '[]'::jsonb))
  from public.threads t where t.id = p_thread;
$$;

create or replace function public.post_assistant_message(p_thread uuid, p_content text)
returns uuid
language sql security definer set search_path = public as $$
  insert into public.messages (thread_id, role, content, user_id)
  values (p_thread, 'assistant', left(coalesce(p_content, ''), 60000), null)
  returning id;
$$;

create or replace function public.update_assistant_message(p_id uuid, p_content text)
returns void
language sql security definer set search_path = public as $$
  update public.messages set content = left(coalesce(p_content, ''), 60000)
   where id = p_id and role = 'assistant';
$$;

create or replace function public.finish_chat(p_user_message uuid, p_status text)
returns void
language plpgsql security definer set search_path = public as $$
begin
  if p_status not in ('done', 'failed') then
    raise exception 'invalid status %', p_status;
  end if;
  update public.messages set reply_status = p_status
   where id = p_user_message and role = 'user';
  update public.threads set updated_at = now()
   where id = (select thread_id from public.messages where id = p_user_message);
end;
$$;

create or replace function public.upsert_memory(p_project uuid, p_key text, p_value jsonb, p_kind text default 'chat')
returns void
language sql security definer set search_path = public as $$
  insert into public.memory_entries (project_id, kind, key, value)
  values (p_project, left(p_kind, 40), left(p_key, 120), coalesce(p_value, '{}'::jsonb))
  on conflict (project_id, kind, key) do update set value = excluded.value, updated_at = now();
$$;

revoke all on function public.claim_chat(text, int)                            from public, anon, authenticated;
revoke all on function public.chat_context(uuid, int)                          from public, anon, authenticated;
revoke all on function public.post_assistant_message(uuid, text)               from public, anon, authenticated;
revoke all on function public.update_assistant_message(uuid, text)             from public, anon, authenticated;
revoke all on function public.finish_chat(uuid, text)                          from public, anon, authenticated;
revoke all on function public.upsert_memory(uuid, text, jsonb, text)          from public, anon, authenticated;
grant execute on function public.claim_chat(text, int)                         to service_role;
grant execute on function public.chat_context(uuid, int)                       to service_role;
grant execute on function public.post_assistant_message(uuid, text)            to service_role;
grant execute on function public.update_assistant_message(uuid, text)          to service_role;
grant execute on function public.finish_chat(uuid, text)                       to service_role;
grant execute on function public.upsert_memory(uuid, text, jsonb, text)       to service_role;

-- 0005 revoked UPDATE on messages from the web app; keep it that way. Users
-- may delete their own thread through the threads policy (cascade).
