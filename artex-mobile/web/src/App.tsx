import { useEffect, useState } from 'react'
import type { Session } from '@supabase/supabase-js'
import { supabase } from './lib/supabase'
import type { Project, Task } from './lib/api'
import Auth from './screens/Auth'
import Projects from './screens/Projects'
import ProjectView from './screens/ProjectView'
import TaskView from './screens/TaskView'
import MemoryView from './screens/MemoryView'
import Chat from './screens/Chat'
import Connectors from './screens/Connectors'

type Route =
  | { name: 'projects' }
  | { name: 'project'; project: Project }
  | { name: 'task'; taskId: string; project: Project }
  | { name: 'memory'; project: Project }
  | { name: 'chat'; project: Project }
  | { name: 'connectors' }

export default function App() {
  const [session, setSession] = useState<Session | null>(null)
  const [ready, setReady] = useState(false)
  const [route, setRoute] = useState<Route>({ name: 'projects' })

  useEffect(() => {
    supabase.auth.getSession().then(({ data }) => {
      setSession(data.session)
      setReady(true)
    })
    const { data: sub } = supabase.auth.onAuthStateChange((_event, next) => setSession(next))
    return () => sub.subscription.unsubscribe()
  }, [])

  if (!ready) return <div className="auth"><p className="muted">بفتح…</p></div>
  if (!session) return <Auth />

  return (
    <div className="app">
      <header className="topbar">
        <button className="link" onClick={() => setRoute({ name: 'projects' })}>ARTEX-Mobile</button>
        <span>
          <button className="link" onClick={() => setRoute({ name: 'connectors' })}>الخزنة</button>
          <button className="link" onClick={() => supabase.auth.signOut()}>خروج</button>
        </span>
      </header>

      <main>
        {route.name === 'projects' && (
          <Projects onOpen={(project) => setRoute({ name: 'project', project })} />
        )}
        {route.name === 'project' && (
          <ProjectView
            project={route.project}
            onOpenTask={(task: Task) => setRoute({ name: 'task', taskId: task.id, project: route.project })}
            onOpenMemory={() => setRoute({ name: 'memory', project: route.project })}
            onOpenChat={() => setRoute({ name: 'chat', project: route.project })}
          />
        )}
        {route.name === 'task' && (
          <TaskView taskId={route.taskId} onBack={() => setRoute({ name: 'project', project: route.project })} />
        )}
        {route.name === 'connectors' && <Connectors onBack={() => setRoute({ name: 'projects' })} />}
        {route.name === 'chat' && (
          <Chat project={route.project} onBack={() => setRoute({ name: 'project', project: route.project })} />
        )}
        {route.name === 'memory' && (
          <MemoryView project={route.project} onBack={() => setRoute({ name: 'project', project: route.project })} />
        )}
      </main>
    </div>
  )
}
