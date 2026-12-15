// What the signed-in cashier may do, and the supervisor-PIN prompt.
//
// Buttons read access.can() so an action the cashier's role does not allow
// is greyed out up front (with a lock where a supervisor can approve it),
// instead of failing at payment. access.approve() opens the one supervisor
// prompt (SupervisorPrompt.svelte) and resolves with the grant, or null when
// it was cancelled.
import { desktop, type Session } from './desktop';

/** Supervisor permission a grant is minted for, per kind of approval. */
export const APPROVE = {
  /** Discounts above the limit and price changes: the grant the sale carries. */
  sale: 'pos.discount.override',
  /** Everything else that only needs a supervisor present (cancel, remove line…). */
  general: 'pos.supervisor.authorize',
} as const;

export interface ApprovalRequest {
  /** Permission the supervisor must hold (APPROVE.*). */
  perm: string;
  /** Why approval is needed — shown above the PIN pad. */
  reason: string;
  title?: string;
}

interface Pending extends ApprovalRequest {
  resolve: (grant: string | null) => void;
}

class Access {
  session = $state<Session | null>(null);
  pending = $state<Pending | null>(null);
  error = $state('');
  busy = $state(false);

  #perms = $derived(new Set(this.session?.permissions ?? []));

  can(perm: string): boolean {
    return this.#perms.has(perm);
  }

  /** Any of the permissions. */
  canAny(...perms: string[]): boolean {
    return perms.some((p) => this.#perms.has(p));
  }

  /** The cashier's discount ceiling in percent, or null for none. */
  get maxDiscount(): number | null {
    const raw = this.session?.max_discount_percent;
    if (raw === null || raw === undefined || raw === '') return null;
    const n = Number(raw);
    return Number.isFinite(n) ? n : null;
  }

  /** Asks for a supervisor PIN. Resolves with the grant, or null if cancelled. */
  approve(req: ApprovalRequest): Promise<string | null> {
    this.pending?.resolve(null); // only one prompt at a time
    this.error = '';
    this.busy = false;
    return new Promise((resolve) => {
      this.pending = { ...req, resolve };
    });
  }

  /** Runs fn when the cashier holds perm, else after a supervisor approves. */
  async gate(perm: string, reason: string, fn: (grant: string) => void | Promise<void>): Promise<boolean> {
    if (this.can(perm)) {
      await fn('');
      return true;
    }
    const grant = await this.approve({ perm: APPROVE.general, reason });
    if (grant === null) return false;
    await fn(grant);
    return true;
  }

  async submitPin(pin: string): Promise<void> {
    const p = this.pending;
    const bridge = desktop();
    if (!p || !bridge || this.busy) return;
    this.busy = true;
    this.error = '';
    try {
      const res = await bridge.Authorize(p.perm, pin);
      this.pending = null;
      p.resolve(res.grant || 'approved');
    } catch (e) {
      this.error = typeof e === 'string' && e ? e : e instanceof Error ? e.message : 'Not authorised';
    } finally {
      this.busy = false;
    }
  }

  cancel(): void {
    const p = this.pending;
    this.pending = null;
    p?.resolve(null);
  }
}

export const access = new Access();
