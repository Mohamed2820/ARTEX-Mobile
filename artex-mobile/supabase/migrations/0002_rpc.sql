-- ARTEX-Mobile · 0002_rpc
-- The worker contract used by ريمو (the remote agent). Every function is
-- SECURITY DEFINER and executable only by service_role: the agent key never
-- reaches the browser, and the web app never moves a task between states.

create or replace function public.register_agent(
  p_agent_id text,
  p_host     text default '',
  p_meta     jsonb default '{}'::jsonb
) returns void
language sql security definer set search_path = public as $$
  insert into public.agents (id, name, kind, host, last_seen_at, meta)
  values (p_agent_id, 'ريمو', 'remo', p_host, now(), p_meta)
  on conflict (id) do update
    set last_seen_at = now(), host = excluded.host, meta = excluded.meta;
$$;

-- Claim the next runnable task atomically. A task is runnable when it is
-- queued, or when its lease expired (Codespaces stopped mid-run) and it still
-- has attempts left. FOR UPDATE SKIP LOCKED keeps two workers from colliding.
create or replace function public.claim_task(
  p_agent_id      text,
  p_lease_seconds int  default 120,
  p_runners       text[] default null
) returns setof public.tasks
language plpgsql security definer set search_path = public as $$
declare
  v_task public.tasks;
begin
  perform public.register_agent(p_agent_id);

  select t.* into v_task
  from public.tasks t
  where (t.status = 'queued'
         or (t.status in ('claimed', 'running') and t.lease_expires_at < now()))
    and t.attempts < t.max_attempts
    and (p_runners is null or t.runner = any (p_runners))
  order by t.priority desc, t.created_at
  for update skip locked
  limit 1;

  if v_task.id is null then
    return;
  end if;

  update public.tasks t
     set status           = 'running',
         lease_owner      = p_agent_id,
         lease_expires_at = now() + make_interval(secs => p_lease_seconds),
         attempts         = t.attempts + 1,
         started_at       = coalesce(t.started_at, now()),
         finished_at      = null
   where t.id = v_task.id
  returning * into v_task;

  insert into public.task_events (task_id, seq, kind, content)
  values (v_task.id,
          coalesce((select max(e.seq) from public.task_events e where e.task_id = v_task.id), 0) + 1,
          'status',
          case when v_task.attempts > 1 then 'استئناف بعد انقطاع' else 'بدأ التنفيذ' end);

  return next v_task;
end;
$$;

create or replace function public.heartbeat_task(
  p_task_id       uuid,
  p_agent_id      text,
  p_lease_seconds int default 120
) returns boolean
language sql security definer set search_path = public as $$
  with upd as (
    update public.tasks t
       set lease_expires_at = now() + make_interval(secs => p_lease_seconds)
     where t.id = p_task_id
       and t.lease_owner = p_agent_id
       and t.status in ('claimed', 'running')
    returning 1
  )
  select exists (select 1 from upd);
$$;

create or replace function public.append_event(
  p_task_id uuid,
  p_kind    text,
  p_content text default '',
  p_data    jsonb default '{}'::jsonb
) returns int
language plpgsql security definer set search_path = public as $$
declare
  v_seq int;
begin
  select coalesce(max(e.seq), 0) + 1 into v_seq
  from public.task_events e where e.task_id = p_task_id;

  insert into public.task_events (task_id, seq, kind, content, data)
  values (p_task_id, v_seq, p_kind, left(coalesce(p_content, ''), 20000), coalesce(p_data, '{}'::jsonb));

  return v_seq;
end;
$$;

create or replace function public.save_checkpoint(
  p_task_id uuid,
  p_step_no int,
  p_state   jsonb default '{}'::jsonb
) returns void
language sql security definer set search_path = public as $$
  insert into public.checkpoints (task_id, step_no, state)
  values (p_task_id, p_step_no, coalesce(p_state, '{}'::jsonb))
  on conflict (task_id, step_no) do update set state = excluded.state, created_at = now();

  insert into public.task_events (task_id, seq, kind, content, data)
  values (p_task_id,
          coalesce((select max(e.seq) from public.task_events e where e.task_id = p_task_id), 0) + 1,
          'checkpoint',
          format('نقطة استكمال %s', p_step_no),
          coalesce(p_state, '{}'::jsonb));
$$;

-- Everything a restarted worker needs to continue instead of starting over.
create or replace function public.resume_state(p_task_id uuid) returns jsonb
language sql stable security definer set search_path = public as $$
  select coalesce(
    (select jsonb_build_object('step_no', c.step_no, 'state', c.state)
       from public.checkpoints c
      where c.task_id = p_task_id
      order by c.step_no desc
      limit 1),
    '{"step_no": 0, "state": {}}'::jsonb);
$$;

create or replace function public.complete_task(
  p_task_id  uuid,
  p_agent_id text,
  p_status   text,
  p_result   jsonb default '{}'::jsonb
) returns boolean
language plpgsql security definer set search_path = public as $$
declare
  v_ok boolean;
begin
  if p_status not in ('succeeded', 'failed', 'canceled') then
    raise exception 'invalid terminal status: %', p_status;
  end if;

  update public.tasks t
     set status           = p_status::public.task_status,
         result           = coalesce(p_result, '{}'::jsonb),
         finished_at      = now(),
         lease_owner      = null,
         lease_expires_at = null
   where t.id = p_task_id
     and (t.lease_owner = p_agent_id or p_agent_id = 'system')
  returning true into v_ok;

  if coalesce(v_ok, false) then
    insert into public.task_events (task_id, seq, kind, content, data)
    values (p_task_id,
            coalesce((select max(e.seq) from public.task_events e where e.task_id = p_task_id), 0) + 1,
            'status',
            case p_status when 'succeeded' then 'خلصت' when 'failed' then 'فشلت' else 'اتلغت' end,
            coalesce(p_result, '{}'::jsonb));
  end if;

  return coalesce(v_ok, false);
end;
$$;

-- Put a task back in the queue for a retry, or fail it for good.
create or replace function public.retry_or_fail(
  p_task_id uuid,
  p_reason  text default ''
) returns text
language plpgsql security definer set search_path = public as $$
declare
  v_task public.tasks;
begin
  select * into v_task from public.tasks where id = p_task_id for update;
  if v_task.id is null then
    return 'missing';
  end if;

  if v_task.attempts < v_task.max_attempts then
    update public.tasks
       set status = 'queued', lease_owner = null, lease_expires_at = null
     where id = p_task_id;
    perform public.append_event(p_task_id, 'status', 'هتعيد المحاولة: ' || coalesce(p_reason, ''));
    return 'queued';
  end if;

  update public.tasks
     set status = 'failed', finished_at = now(),
         lease_owner = null, lease_expires_at = null,
         result = jsonb_build_object('error', coalesce(p_reason, ''))
   where id = p_task_id;
  perform public.append_event(p_task_id, 'status', 'فشلت: ' || coalesce(p_reason, ''));
  return 'failed';
end;
$$;

-- Housekeeping: leases of workers that vanished (Codespaces stopped) are
-- released so the next worker can resume them.
create or replace function public.expire_leases() returns int
language plpgsql security definer set search_path = public as $$
declare
  v_count int;
begin
  with expired as (
    update public.tasks t
       set lease_owner = null, lease_expires_at = null
     where t.status in ('claimed', 'running')
       and t.lease_expires_at < now() - interval '5 minutes'
    returning 1
  )
  select count(*) into v_count from expired;
  return v_count;
end;
$$;

-- --------------------------------------------------------------- privileges
revoke all on function public.register_agent(text, text, jsonb)         from public, anon, authenticated;
revoke all on function public.claim_task(text, int, text[])             from public, anon, authenticated;
revoke all on function public.heartbeat_task(uuid, text, int)           from public, anon, authenticated;
revoke all on function public.append_event(uuid, text, text, jsonb)     from public, anon, authenticated;
revoke all on function public.save_checkpoint(uuid, int, jsonb)         from public, anon, authenticated;
revoke all on function public.resume_state(uuid)                        from public, anon, authenticated;
revoke all on function public.complete_task(uuid, text, text, jsonb)    from public, anon, authenticated;
revoke all on function public.retry_or_fail(uuid, text)                 from public, anon, authenticated;
revoke all on function public.expire_leases()                           from public, anon, authenticated;

grant execute on function public.register_agent(text, text, jsonb)      to service_role;
grant execute on function public.claim_task(text, int, text[])          to service_role;
grant execute on function public.heartbeat_task(uuid, text, int)        to service_role;
grant execute on function public.append_event(uuid, text, text, jsonb)  to service_role;
grant execute on function public.save_checkpoint(uuid, int, jsonb)      to service_role;
grant execute on function public.resume_state(uuid)                     to service_role;
grant execute on function public.complete_task(uuid, text, text, jsonb) to service_role;
grant execute on function public.retry_or_fail(uuid, text)              to service_role;
grant execute on function public.expire_leases()                        to service_role;
