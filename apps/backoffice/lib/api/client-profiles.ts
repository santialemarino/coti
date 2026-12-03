// Where an accepted sale stands with its invoice; a waiting voucher wins over the rest.
export type SaleInvoiceStatus = 'INVOICED' | 'PENDING' | 'WAIVED' | 'UNINVOICED';

export function isNonBuyingTag(tag: { automatic?: boolean; name: string }): boolean {
  return tag.automatic === true && tag.name === 'Abandonador';
}

export interface ClientTagRaw {
  automatic?: boolean;
  id: string;
  name: string;
  created_at: string;
}

export interface ClientContactDestination {
  kind: 'WHATSAPP' | 'EMAIL';
  value: string;
  primary: boolean;
}

export interface ClientRaw {
  contacts?: ClientContactDestination[];
  tax_id?: string | null;
  id: string;
  name: string | null;
  phone: string | null;
  email: string | null;
  origin_channel: string | null;
  notes: string | null;
  created_at: string;
  updated_at: string;
}

export interface ClientSummaryRaw extends ClientRaw {
  registered: boolean;
  name_pending: boolean;
  tags: ClientTagRaw[];
  accepted_quote_count: number;
  last_accepted_at: string | null;
}

export interface ClientListRaw {
  items: ClientSummaryRaw[];
}

export interface ClientTagListRaw {
  items: ClientTagRaw[];
}

export interface ClientSaleRaw {
  quote_id: string;
  rfq_id: string;
  quote_number: number;
  branch_id: string;
  branch_name: string;
  total: string;
  accepted_at: string;
  invoice_status: SaleInvoiceStatus;
}

interface ClientActivityRaw {
  open_quotes: number;
  accepted_count: number;
  last_accepted_at: string | null;
  average_ticket: string | null;
}

export interface ClientProfileRaw {
  deletable?: boolean;
  name_pending: boolean;
  activity?: ClientActivityRaw;
  excluded_tags?: ClientTagRaw[];
  client: ClientRaw;
  registered: boolean;
  tags: ClientTagRaw[];
  sales: ClientSaleRaw[];
}

export interface ClientMatchRaw {
  registered: boolean;
  client: ClientRaw;
  tags: ClientTagRaw[];
}

export interface QuoteClientAssociationRaw {
  current_client: ClientMatchRaw | null;
  suggestions: ClientMatchRaw[];
  contact_hints: {
    tax_id?: string | null;
    name?: string | null;
    phone: string | null;
    email: string | null;
  };
  available_tags: ClientTagRaw[];
}

export interface ClientTag {
  automatic?: boolean;
  id: string;
  name: string;
  createdAt: string;
}

export interface Client {
  contacts?: ClientContactDestination[];
  taxId?: string | null;
  id: string;
  name: string | null;
  phone: string | null;
  email: string | null;
  originChannel: string | null;
  notes: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface ClientSummary extends Client {
  registered: boolean;
  namePending: boolean;
  tags: ClientTag[];
  acceptedQuoteCount: number;
  lastAcceptedAt: string | null;
}

export interface ClientSale {
  quoteId: string;
  rfqId: string;
  quoteNumber: number;
  branchId: string;
  branchName: string;
  total: string;
  acceptedAt: string;
  invoiceStatus: SaleInvoiceStatus;
}

export interface ClientActivity {
  openQuotes: number;
  acceptedCount: number;
  lastAcceptedAt: string | null;
  averageTicket: string | null;
}

export interface ClientProfile {
  deletable?: boolean;
  namePending: boolean;
  activity: ClientActivity;
  excludedTags?: ClientTag[];
  client: Client;
  // A customer account manages the profile, so the seller neither renames nor merges it.
  registered: boolean;
  tags: ClientTag[];
  sales: ClientSale[];
}

export interface ClientMatch {
  registered: boolean;
  client: Client;
  tags: ClientTag[];
}

export interface QuoteClientAssociation {
  currentClient: ClientMatch | null;
  suggestions: ClientMatch[];
  contactHints: {
    taxId?: string | null;
    name?: string | null;
    phone: string | null;
    email: string | null;
  };
  availableTags: ClientTag[];
}

export function mapClient(raw: ClientRaw): Client {
  return {
    ...(raw.contacts ? { contacts: raw.contacts } : {}),
    id: raw.id,
    taxId: raw.tax_id ?? null,
    name: raw.name,
    phone: raw.phone,
    email: raw.email,
    originChannel: raw.origin_channel,
    notes: raw.notes,
    createdAt: raw.created_at,
    updatedAt: raw.updated_at,
  };
}

export function mapClientTag(raw: ClientTagRaw): ClientTag {
  return {
    id: raw.id,
    name: raw.name,
    createdAt: raw.created_at,
    ...(raw.automatic && { automatic: true }),
  };
}

export function mapClientSummary(raw: ClientSummaryRaw): ClientSummary {
  return {
    ...mapClient(raw),
    registered: raw.registered,
    namePending: raw.name_pending,
    tags: raw.tags.map(mapClientTag),
    acceptedQuoteCount: raw.accepted_quote_count,
    lastAcceptedAt: raw.last_accepted_at,
  };
}

export function clientMatchFromSummary(summary: ClientSummary): ClientMatch {
  return {
    registered: summary.registered,
    client: {
      id: summary.id,
      ...(summary.contacts ? { contacts: summary.contacts } : {}),
      taxId: summary.taxId ?? null,
      name: summary.name,
      phone: summary.phone,
      email: summary.email,
      originChannel: summary.originChannel,
      notes: summary.notes,
      createdAt: summary.createdAt,
      updatedAt: summary.updatedAt,
    },
    tags: summary.tags.filter((tag) => !tag.automatic),
  };
}

export function mapClientProfile(raw: ClientProfileRaw): ClientProfile {
  return {
    activity: {
      openQuotes: raw.activity?.open_quotes ?? 0,
      acceptedCount: raw.activity?.accepted_count ?? 0,
      lastAcceptedAt: raw.activity?.last_accepted_at ?? null,
      averageTicket: raw.activity?.average_ticket ?? null,
    },
    client: mapClient(raw.client),
    deletable: raw.deletable ?? false,
    registered: raw.registered,
    namePending: raw.name_pending,
    excludedTags: (raw.excluded_tags ?? []).map(mapClientTag),
    tags: raw.tags.map(mapClientTag),
    sales: raw.sales.map((sale) => ({
      quoteId: sale.quote_id,
      rfqId: sale.rfq_id,
      quoteNumber: sale.quote_number,
      branchId: sale.branch_id,
      branchName: sale.branch_name,
      total: sale.total,
      acceptedAt: sale.accepted_at,
      invoiceStatus: sale.invoice_status,
    })),
  };
}

export function mapClientMatch(raw: ClientMatchRaw): ClientMatch {
  return {
    registered: raw.registered,
    client: mapClient(raw.client),
    tags: raw.tags.map(mapClientTag),
  };
}

export function mapQuoteClientAssociation(raw: QuoteClientAssociationRaw): QuoteClientAssociation {
  return {
    currentClient: raw.current_client ? mapClientMatch(raw.current_client) : null,
    suggestions: raw.suggestions.map(mapClientMatch),
    contactHints: {
      taxId: raw.contact_hints.tax_id ?? null,
      name: raw.contact_hints.name ?? null,
      phone: raw.contact_hints.phone,
      email: raw.contact_hints.email,
    },
    availableTags: raw.available_tags.map(mapClientTag),
  };
}

export function clientDisplayName(client: Client, fallback: string): string {
  return client.name ?? client.email ?? client.phone ?? fallback;
}
