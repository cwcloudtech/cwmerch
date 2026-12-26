// The API's types: the structures generated from the Go code (types.gen.ts),
// and the answers the API builds on the fly, which no structure describes.
import type {
  AddressField,
  AIConversation,
  CheckoutField,
  ContentImage,
  DeliveryCalendar,
  ExternalImage,
  MediaImportJob,
  MediaMoveJob,
  Order,
  OrderNote,
  PendingImage,
  UserMeResponse,
  WebAuthnCredential,
} from "./types.gen";
import type { Paged } from "./client";

export * from "./types.gen";

export interface CheckoutFieldsResponse {
  fields: CheckoutField[];
  address: AddressField[];
  shippingAddress: AddressField[] | null;
  phoneValidation: string;
}

export interface ImageImportStatus {
  total: number;
  pending: number;
  appearance: ExternalImage[];
  content: number;
  contentSamples: ContentImage[];
  job: MediaImportJob | null;
  imported: number;
  wordpressUrl: string;
}

export interface ImageImportItems {
  page: Paged<PendingImage>;
  counts: Record<string, number>;
  total: number;
  imported: number;
  job: MediaImportJob | null;
}

export interface MediaStorageStatus {
  storage: string;
  s3: { configured: boolean; bucket?: string; endpoint?: string; prefix?: string };
  counts: Record<string, number>;
  job: MediaMoveJob | null;
}

export interface ShopifyConfig {
  redirectUri: string;
  scopes: string;
  apiVersion?: string;
  saved: { shop?: string; method?: string; clientId?: string; hasSecret?: boolean; hasToken?: boolean; savedAt?: string };
  canSave: boolean;
}

export interface ReceivedOrder extends Order {
  // the order's invoice / purchase order (PDF)
  documentUrl?: string;
}

export interface CustomerOrder {
  order: Order;
  notes: OrderNote[];
  paymentInstructions: string;
}

// A conversation reopened: its files stay downloadable that long.
export interface AIConversationView extends AIConversation {
  downloadTtlSeconds?: number;
}

export interface DeliveryCalendarSettings {
  calendar: DeliveryCalendar;
  today: string;
  available: string[];
}

export interface MfaStatus {
  totpEnabled: boolean;
  webauthnCredentials: WebAuthnCredential[];
}

export interface TotpSetup {
  secret: string;
  otpauthUrl: string;
  qrCodePng: string;
}

export interface UsersPage {
  startIndex: number;
  maxResults: number;
  totalResults: number;
  results: UserMeResponse[];
}
