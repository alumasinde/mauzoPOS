// Bridge to Go methods bound by Wails (backend/desktop/bindings).
// The POS talks to the central API from Go, never directly from the WebView,
// so terminal credentials never reach JavaScript.

export interface TerminalInfo {
  version: string;
  api_base_url: string;
  activated: boolean;
  terminal: string;
  branch: string;
  tenant: string;
  business_type: string;
}

export interface ServerStatus {
  reachable: boolean;
  status: string;
  version: string;
  latency_ms: number;
  error?: string;
}

export interface Status {
  online: boolean;
  last_sync: string;
  printer: string; // ready | offline | not_configured
  pending_sales: number;
  /** Offline sales the server refused - need a supervisor. */
  failed_sales: number;
  /** RFC3339 UTC of the oldest sale waiting to upload ('' when none). */
  oldest_pending_at?: string;
  /** RFC3339 UTC of the next upload retry ('' = next pass). */
  next_attempt_at?: string;
  last_upload_at?: string;
  last_error?: string;
  /** Sales kept for a business this till is no longer paired with. */
  other_business?: number;
  /** A newer till build the platform published (null = up to date). */
  update?: AppUpdate | null;
}

export interface AppUpdate {
  version: string;
  download_url: string;
  sha256: string;
  notes: string;
  /** This till's version is no longer supported. */
  required: boolean;
}

export interface Cashier {
  id: string;
  name: string;
  role_name: string;
}

export interface Session {
  cashier_id: string;
  name: string;
  role_name: string;
  permissions: string[];
  since: string;
  /** Manual discount ceiling in percent of a line (null = no limit). */
  max_discount_percent?: string | null;
}

export interface Product {
  id: number;
  public_id: string;
  sku: string;
  name: string;
  kind: string;
  category_id: number;
  unit_code: string;
  sell_by: string; // unit | weight
  price: string;
  vat_rate: string | null;
  track_stock: boolean;
  /** Resolved age restriction (product, else category); null = none. */
  min_age?: number | null;
  variant_id: number;
  variant_name: string;
}

export interface Category {
  id: number;
  public_id: string;
  name: string;
  sort: number;
  count: number;
}

export interface ScannedItem {
  product: Product;
  qty: string;
  price_override: string;
  unknown: boolean;
  /** Price-embedded scale label the price came from ('' otherwise). */
  scale_code: string;
}

export interface QuoteLine {
  product_id: number;
  variant_id: number;
  category_id: number;
  qty: string;
  /** Embedded/authorized price - replaces the resolved price. */
  price_override?: string;
  /** Cashier's manual amount off the line. */
  line_discount?: string;
}

export interface PricedLine extends QuoteLine {
  unit_price: string;
  discount: string;
  total: string;
  promo_name?: string;
  source: string;
}

export interface Quote {
  subtotal: string;
  discount: string;
  vat: string;
  total: string;
  lines: PricedLine[];
}

export interface Held {
  id: string;
  label: string;
  cart: string;
  held_by: string;
  held_at: string;
  source: string; // server | local
}

export interface SyncResult {
  ok: boolean;
  at: string;
  /** The whole catalog was replaced (first sync, or the mirror had drifted). */
  full?: boolean;
  /** Products archived since the last sync, removed from this till. */
  removed?: number;
  products: number;
  categories: number;
  cashiers: number;
  error?: string;
}

export interface ActivateResult {
  token: string;
  terminal: {
    id: string;
    name: string;
    branch: string;
    tenant: string;
    slug: string;
    business_type: string;
  };
}

export interface PayResult {
  sale_id: string;
  receipt_no: number;
  total: string;
  change_due: string;
  offline: boolean;
  /** The receipt printed automatically. */
  printed: boolean;
  /** PrintLast() has an unprinted receipt for this sale. */
  can_print: boolean;
  print_error?: string;
  /** Saved PDF when the till prints to PDF. */
  receipt_file?: string;
}

export interface ReprintResult {
  copy_no: number;
  printed: boolean;
  error?: string;
  file?: string;
}

/** One M-Pesa feed transaction (server wire shape). */
export interface MpesaTxn {
  public_id: string;
  kind: string; // stk | c2b
  status: string; // pending | success | failed | cancelled | timeout | reversed…
  trans_id?: string;
  checkout_request_id?: string;
  phone: string;
  payer_name: string;
  amount: string;
  account_ref: string;
  result_desc: string;
  trans_time?: string;
  created_at: string;
}

/** One SSE feed event from the Go pump. */
export interface MpesaFeedEvent {
  kind: string; // collection | reversal | stk (a prompt's result)
  txn: MpesaTxn;
}

export type PrinterKind = 'none' | 'windows' | 'network' | 'pdf' | 'file';
export type AutoPrint = 'default' | 'always' | 'never';

export interface AuthorizeResult {
  name: string;
  grant: string;
}

export interface Customer {
  id: string;
  code: string;
  name: string;
  phone: string;
  credit_limit: string;
  credit_balance: string;
}

export interface POSLayout {
  business_type: string;
  grid_columns: number;
  weighted_items: boolean;
  tables_first: boolean;
  age_check: boolean;
  expiry_tracking: boolean;
  show_images: boolean;
  numpad: boolean;
}

export interface TerminalSettings {
  device_name: string;
  api_url: string;
  printer_kind: PrinterKind;
  /** Installed Windows printer, or a file path for the file printer. */
  printer_name: string;
  printer_host: string;
  printer_port: number;
  auto_print: AutoPrint;
  /** Paper width of the branch receipt layout (read-only). */
  paper_width: number;
  auto_lock_seconds: number;
  business_type: string;
  sync_cursor: string;
}

export interface PriceCheckResult {
  unknown?: boolean;
  code?: string;
  name?: string;
  sku?: string;
  price?: string;
  unit?: string;
  sell_by?: string;
}

interface DesktopApp {
  Info(): Promise<TerminalInfo>;
  CheckServer(): Promise<ServerStatus>;
  Status(): Promise<Status>;
  Activate(req: { api_url: string; code: string; device_name: string }): Promise<ActivateResult>;
  Sync(): Promise<SyncResult>;
  LastSync(): Promise<string>;
  Cashiers(): Promise<Cashier[]>;
  Login(cashierID: string, pin: string): Promise<Session>;
  Logout(): Promise<void>;
  CurrentSession(): Promise<Session | null>;
  Authorize(permission: string, pin: string): Promise<AuthorizeResult>;
  Can(permission: string): Promise<boolean>;
  /** Why this cart needs a supervisor with the current cashier ('' = it doesn't). */
  SupervisorReason(cartJSON: string): Promise<string>;
  Categories(): Promise<Category[]>;
  Grid(categoryID: number): Promise<Product[]>;
  SearchProducts(q: string): Promise<Product[]>;
  Scan(code: string): Promise<ScannedItem>;
  PriceCheck(code: string): Promise<PriceCheckResult>;
  Quote(lines: QuoteLine[]): Promise<Quote>;
  Hold(label: string, cartJSON: string): Promise<Held>;
  HeldList(): Promise<Held[]>;
  RecallHeld(id: string): Promise<Held>;
  CancelHeld(id: string): Promise<void>;
  Pay(
    paymentsJSON: string,
    cartJSON: string,
    orderDiscount: string,
    customerID: string,
    grant: string,
    note: string,
    /** Business buyer's KRA PIN / name for the eTIMS invoice ('' = none). */
    buyerPIN: string,
    buyerName: string,
    /** Cashier attested the buyer meets the restricted lines' min age. */
    ageVerified: boolean,
  ): Promise<PayResult>;
  SyncPending(): Promise<number>;
  /** One weight read off the configured serial scale. */
  ReadScale(): Promise<{ kg: number; stable: boolean }>;
  PendingSales(): Promise<number>;
  Heartbeat(): Promise<boolean>;
  SaleDetail(ref: string): Promise<unknown>;
  Customers(search: string): Promise<Customer[]>;
  GetSettings(): Promise<TerminalSettings>;
  Layout(): Promise<POSLayout>;
  SaveSettings(s: TerminalSettings): Promise<void>;
  ListPrinters(): Promise<string[]>;
  TestPrint(): Promise<void>;
  /** Resolves to the saved PDF path when printing to PDF, else ''. */
  PrintLast(): Promise<string>;
  OpenReceiptFile(path: string): Promise<void>;
  Reprint(ref: string, grant: string): Promise<ReprintResult>;
  OpenDrawer(): Promise<void>;
  MpesaPush(phone: string, amount: string, accountRef: string): Promise<MpesaTxn>;
  MpesaStatus(id: string): Promise<MpesaTxn>;
  MpesaRecent(): Promise<{ items: MpesaTxn[] }>;
  MpesaAllocate(id: string, saleRef: string): Promise<void>;
  MpesaFeedStart(): Promise<void>;
  MpesaFeedStop(): Promise<void>;
  PaymentMethods(): Promise<string[]>;
  FailedSales(): Promise<FailedSale[]>;
  RetryFailedSale(id: string): Promise<number>;
  /** Exits the app - the frameless kiosk build has no window chrome. */
  Quit(): Promise<void>;
  /** Opens the newer build's installer download in the browser. */
  OpenUpdate(): Promise<void>;
  ShiftStatus(): Promise<{ shift: Shift | null }>;
  ShiftOpen(floatAmount: string): Promise<Shift>;
  ShiftCash(direction: string, amount: string, reason: string): Promise<unknown>;
  /** Audits a no-sale drawer open, then kicks the drawer. */
  ShiftDrawer(): Promise<void>;
  /** Running totals for the open shift. */
  ShiftXReport(): Promise<ShiftReport>;
  ShiftReport(shiftID: string): Promise<ShiftReport>;
  /** Blind-count close; resolves to the Z-report. */
  ShiftClose(declared: string, note: string): Promise<ShiftReport>;
  PrintShiftReport(report: ShiftReport): Promise<string>;
}

export type { FailedSale, Shift, ShiftReport } from './types';
import type { FailedSale, Shift, ShiftReport } from './types';

declare global {
  interface Window {
    go?: { bindings?: { App?: DesktopApp } };
  }
}

/** Returns the Go bridge, or null when running in a plain browser (vite dev). */
export function desktop(): DesktopApp | null {
  return window.go?.bindings?.App ?? null;
}
