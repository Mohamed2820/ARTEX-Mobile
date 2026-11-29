-- ARTEX-Mobile · 0009_attachments
-- Image attachments on user chat messages: small JPEG data URLs (the web app
-- shrinks them first). Stored on the message so history keeps them.
alter table public.messages
  add column if not exists attachments jsonb not null default '[]'::jsonb;

alter table public.messages drop constraint if exists messages_attachments_ok;
alter table public.messages add constraint messages_attachments_ok
  check (jsonb_typeof(attachments) = 'array'
         and jsonb_array_length(attachments) <= 4
         and pg_column_size(attachments) <= 1500000);

-- chat_context now also returns the image data URLs of each user message.
create or replace function public.chat_context(p_thread uuid, p_limit int default 30)
returns jsonb
language sql stable security definer set search_path = public as $$
  select jsonb_build_object(
    'project_id', t.project_id,
    'messages', coalesce((
      select jsonb_agg(jsonb_build_object('role', x.role, 'content', x.content,
               'images', case when x.role = 'user' then
                   coalesce((select jsonb_agg(a->>'dataUrl') from jsonb_array_elements(x.attachments) a
                              where a->>'kind' = 'image' and (a->>'dataUrl') like 'data:image/%'), '[]'::jsonb)
                 else '[]'::jsonb end)
               order by x.created_at)
      from (select m.role, m.content, m.created_at, m.attachments from public.messages m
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
revoke all on function public.chat_context(uuid, int) from public, anon, authenticated;
grant execute on function public.chat_context(uuid, int) to service_role;
