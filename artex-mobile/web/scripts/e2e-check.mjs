// End-to-end check against a real Supabase project.
// Creates a confirmed test user, signs in with the anon key (the same path the
// web app uses), creates a project and a task, then prints what the user can see.
// Requires: SUPABASE_URL, SUPABASE_SERVICE_ROLE_KEY, SUPABASE_ANON_KEY
// Usage: node web/scripts/e2e-check.mjs
import { createClient } from '@supabase/supabase-js'

const url = process.env.SUPABASE_URL
const serviceKey = process.env.SUPABASE_SERVICE_ROLE_KEY
const anonKey = process.env.SUPABASE_ANON_KEY
if (!url || !serviceKey || !anonKey) {
  console.error('missing SUPABASE_URL / SUPABASE_SERVICE_ROLE_KEY / SUPABASE_ANON_KEY')
  process.exit(2)
}

const admin = createClient(url, serviceKey, { auth: { persistSession: false } })
const stamp = Date.now()
const emailA = `e2e-a-${stamp}@example.com`
const emailB = `e2e-b-${stamp}@example.com`
const password = `Test-${stamp}-Aa1!`

async function makeUser(email) {
  const { data, error } = await admin.auth.admin.createUser({ email, password, email_confirm: true })
  if (error) throw new Error(`createUser ${email}: ${error.message}`)
  return data.user.id
}

async function signIn(email) {
  const client = createClient(url, anonKey, { auth: { persistSession: false } })
  const { error } = await client.auth.signInWithPassword({ email, password })
  if (error) throw new Error(`signIn ${email}: ${error.message}`)
  return client
}

const userA = await makeUser(emailA)
const userB = await makeUser(emailB)
const a = await signIn(emailA)
const b = await signIn(emailB)

// A creates a project through the same insert the UI does.
const { data: project, error: pErr } = await a
  .from('projects')
  .insert({ name: 'E2E مشروع', description: 'اختبار آلي', created_by: userA })
  .select('id,name')
  .single()
if (pErr) throw new Error(`create project: ${pErr.message}`)

const { data: task, error: tErr } = await a
  .from('tasks')
  .insert({
    project_id: project.id,
    title: 'مهمة E2E',
    goal: 'تشغيل أمر واحد',
    runner: 'cloud',
    payload: { steps: [{ run: 'echo e2e-ok' }] },
    created_by: userA,
  })
  .select('id,status')
  .single()
if (tErr) throw new Error(`create task: ${tErr.message}`)

// B must not see A's project or task (RLS).
const { data: bProjects } = await b.from('projects').select('id').eq('id', project.id)
const { data: bTasks } = await b.from('tasks').select('id').eq('id', task.id)

console.log(JSON.stringify({
  userA, userB,
  project_id: project.id,
  task_id: task.id,
  task_status: task.status,
  isolation: { b_sees_project: (bProjects ?? []).length, b_sees_task: (bTasks ?? []).length },
}, null, 2))
