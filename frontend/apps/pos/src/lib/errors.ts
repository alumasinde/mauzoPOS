// Errors from the Go bridge arrive as plain strings (Wails rejects a call
// with the Go error's text), not Error objects — read both.
export function errMsg(e: unknown, fallback: string): string {
  if (typeof e === 'string' && e.trim()) return e.trim();
  if (e instanceof Error && e.message) return e.message;
  if (e && typeof e === 'object' && 'message' in e && typeof e.message === 'string' && e.message) {
    return e.message;
  }
  return fallback;
}

/** Prefix of a Pay error a supervisor PIN can clear (bindings.NeedsSupervisorPrefix). */
export const NEEDS_SUPERVISOR = 'needs_supervisor: ';

/** The reason text when e is a "needs a supervisor" refusal, else ''. */
export function supervisorReason(e: unknown): string {
  const m = errMsg(e, '');
  return m.startsWith(NEEDS_SUPERVISOR) ? m.slice(NEEDS_SUPERVISOR.length) : '';
}
