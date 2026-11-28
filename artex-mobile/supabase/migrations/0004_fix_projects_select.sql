-- ARTEX-Mobile · 0004_fix_projects_select
-- Found by the end-to-end check: INSERT ... RETURNING on projects failed the
-- SELECT policy, because the owner row is added by an AFTER INSERT trigger that
-- has not fired yet when RETURNING is evaluated. A creator can always see the
-- project they just created, so the policy allows that explicitly.

drop policy if exists projects_select on public.projects;
create policy projects_select on public.projects for select
  using (created_by = auth.uid() or public.is_project_member(id));
