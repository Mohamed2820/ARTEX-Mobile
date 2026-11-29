import { supabase } from './supabase'
import type { EventRow } from './format'
import { SECRET_REF_PATTERN } from './format'

export interface Project {
  id: string
  name: string
  description: string
  created_at: string
}

export interface Task {
  id: string
  project_id: string
  title: string
  goal: string
  runner: 'cloud' | 'phone'
  status: string
  payload: { steps?: { run: string }[] }
  result: Record<string, unknown> | null
  attempts: number
  max_attempts: number
  created_at: string
  started_at: string | null
  finished_at: string | null
}

export interface MemoryEntry {
  id: string
  project_id: string
  kind: string
  key: string
  value: Record<string, unknown>
  updated_at: string
}

export interface RemoAgent {
  id: string
  name: string
  host: string
  last_seen_at: string
  online: boolean
}

function unwrap<T>(res: { data: T | null; error: { message: string } | null }): T {
  if (res.error) throw new Error(res.error.message)
  return res.data as T
}

export async function listProjects(): Promise<Project[]> {
  return unwrap(await supabase.from('projects').select('id,name,description,created_at').order('created_at', { ascending: false }))
}

export async function createProject(name: string, description: string): Promise<Project> {
  const { data: userData } = await supabase.auth.getUser()
  const userId = userData.user?.id ?? null
  return unwrap(
    await supabase.from('projects').insert({ name, description, created_by: userId }).select('id,name,description,created_at').single(),
  )
}

export async function listTasks(projectId: string): Promise<Task[]> {
  return unwrap(
    await supabase
      .from('tasks')
      .select('id,project_id,title,goal,runner,status,payload,result,attempts,max_attempts,created_at,started_at,finished_at')
      .eq('project_id', projectId)
      .order('created_at', { ascending: false })
      .limit(50),
  )
}

export async function getTask(taskId: string): Promise<Task> {
  return unwrap(
    await supabase
      .from('tasks')
      .select('id,project_id,title,goal,runner,status,payload,result,attempts,max_attempts,created_at,started_at,finished_at')
      .eq('id', taskId)
      .single(),
  )
}

export async function createTask(input: {
  projectId: string
  title: string
  goal: string
  runner: 'cloud' | 'phone'
  steps: { run: string; connector?: string }[]
}): Promise<Task> {
  const { data: userData } = await supabase.auth.getUser()
  return unwrap(
    await supabase
      .from('tasks')
      .insert({
        project_id: input.projectId,
        title: input.title,
        goal: input.goal,
        runner: input.runner,
        payload: { steps: input.steps },
        created_by: userData.user?.id ?? null,
      })
      .select('*')
      .single(),
  )
}

export async function cancelTask(taskId: string): Promise<void> {
  const res = await supabase.from('tasks').update({ status: 'canceled' }).eq('id', taskId)
  if (res.error) throw new Error(res.error.message)
}

export async function listEvents(taskId: string): Promise<EventRow[]> {
  return unwrap(
    await supabase.from('task_events').select('id,seq,kind,content,created_at').eq('task_id', taskId).order('seq').limit(500),
  )
}

export async function lastCheckpointStep(taskId: string): Promise<number> {
  const rows = unwrap(
    await supabase.from('checkpoints').select('step_no').eq('task_id', taskId).order('step_no', { ascending: false }).limit(1),
  ) as { step_no: number }[]
  return rows.length > 0 ? rows[0].step_no : 0
}

export function subscribeToTask(taskId: string, onChange: () => void): () => void {
  const channel = supabase
    .channel(`task-${taskId}`)
    .on('postgres_changes', { event: '*', schema: 'public', table: 'task_events', filter: `task_id=eq.${taskId}` }, onChange)
    .on('postgres_changes', { event: 'UPDATE', schema: 'public', table: 'tasks', filter: `id=eq.${taskId}` }, onChange)
    .subscribe()
  return () => {
    void supabase.removeChannel(channel)
  }
}

export async function listMemory(projectId: string): Promise<MemoryEntry[]> {
  return unwrap(
    await supabase
      .from('memory_entries')
      .select('id,project_id,kind,key,value,updated_at')
      .eq('project_id', projectId)
      .order('updated_at', { ascending: false })
      .limit(100),
  )
}

export async function addMemory(projectId: string, key: string, text: string): Promise<void> {
  const res = await supabase.from('memory_entries').upsert(
    { project_id: projectId, kind: 'note', key, value: { text } },
    { onConflict: 'project_id,kind,key' },
  )
  if (res.error) throw new Error(res.error.message)
}

export async function listRemoAgents(): Promise<RemoAgent[]> {
  return unwrap(await supabase.from('remo_agents').select('id,name,host,last_seen_at,online'))
}

// ------------------------------------------------------------------ chat
export interface Thread {
  id: string
  project_id: string
  title: string
  updated_at: string
}

export interface ChatMessage {
  id: string
  thread_id: string
  role: 'user' | 'assistant' | 'system' | 'tool'
  content: string
  reply_status: 'pending' | 'working' | 'done' | 'failed' | null
  created_at: string
  attachments?: Attachment[]
}

export interface Attachment {
  kind: 'image'
  name: string
  dataUrl: string
}

const DEFAULT_PROJECT_NAME = 'المحادثات'

// The chat is the home screen, so it needs a project to live in. Reuse the
// default one, else the newest project, else create it.
export async function getChatProject(): Promise<Project> {
  const all = await listProjects()
  return all.find((p) => p.name === DEFAULT_PROJECT_NAME) ?? all[0] ?? (await createProject(DEFAULT_PROJECT_NAME, 'محادثات ARTEX'))
}

export async function listThreads(projectId: string): Promise<Thread[]> {
  return unwrap(
    await supabase.from('threads').select('id,project_id,title,updated_at').eq('project_id', projectId).order('updated_at', { ascending: false }).limit(50),
  )
}

export async function createThread(projectId: string, title: string): Promise<Thread> {
  return unwrap(
    await supabase.from('threads').insert({ project_id: projectId, title: title.slice(0, 80) || 'محادثة جديدة' }).select('id,project_id,title,updated_at').single(),
  )
}

export async function listMessages(threadId: string): Promise<ChatMessage[]> {
  return unwrap(
    await supabase.from('messages').select('id,thread_id,role,content,reply_status,created_at,attachments').eq('thread_id', threadId).order('created_at').limit(500),
  )
}

export async function sendMessage(threadId: string, content: string, attachments: Attachment[] = []): Promise<void> {
  const { data: userData } = await supabase.auth.getUser()
  const res = await supabase
    .from('messages')
    .insert({ thread_id: threadId, role: 'user', content, reply_status: 'pending', user_id: userData.user?.id ?? null, attachments })
  if (res.error) throw new Error(res.error.message)
}

export function subscribeToThread(threadId: string, onChange: () => void): () => void {
  const channel = supabase
    .channel(`thread-${threadId}`)
    .on('postgres_changes', { event: '*', schema: 'public', table: 'messages', filter: `thread_id=eq.${threadId}` }, onChange)
    .subscribe()
  return () => {
    void supabase.removeChannel(channel)
  }
}

// ------------------------------------------------------------ connectors
export interface Connector {
  id: string
  name: string
  provider: string
  secret_ref: string
  scopes: string[]
  enabled: boolean
}

export interface ConnectorRequest {
  id: string
  connector_id: string
  action: string
  status: 'pending' | 'approved' | 'denied' | 'expired' | 'used'
  expires_at: string
  created_at: string
}

export interface AuditRow {
  id: number
  event: string
  detail: string
  at: string
}


export async function listConnectors(): Promise<Connector[]> {
  return unwrap(await supabase.from('connectors').select('id,name,provider,secret_ref,scopes,enabled').order('created_at'))
}

export async function createConnector(c: { name: string; provider: string; secretRef: string; scopes: string[] }): Promise<void> {
  if (!SECRET_REF_PATTERN.test(c.secretRef)) throw new Error('اسم السر لازم يبدأ بـ CONNECTOR_ وحروف كبيرة وأرقام و _ بس')
  const res = await supabase.from('connectors').insert({ name: c.name, provider: c.provider, secret_ref: c.secretRef, scopes: c.scopes })
  if (res.error) throw new Error(res.error.message)
}

export async function setConnectorEnabled(id: string, enabled: boolean): Promise<void> {
  const res = await supabase.from('connectors').update({ enabled }).eq('id', id)
  if (res.error) throw new Error(res.error.message)
}

export async function deleteConnector(id: string): Promise<void> {
  const res = await supabase.from('connectors').delete().eq('id', id)
  if (res.error) throw new Error(res.error.message)
}

export async function listPendingRequests(): Promise<ConnectorRequest[]> {
  return unwrap(
    await supabase
      .from('connector_requests')
      .select('id,connector_id,action,status,expires_at,created_at')
      .eq('status', 'pending')
      .gt('expires_at', new Date().toISOString())
      .order('created_at'),
  )
}

export async function decideRequest(id: string, approve: boolean): Promise<void> {
  const res = await supabase.from('connector_requests').update({ status: approve ? 'approved' : 'denied' }).eq('id', id)
  if (res.error) throw new Error(res.error.message)
}

export async function listAudit(): Promise<AuditRow[]> {
  return unwrap(await supabase.from('connector_audit').select('id,event,detail,at').order('at', { ascending: false }).limit(30))
}
