/// <reference types="vite/client" />
import type { DetailedHTMLProps, HTMLAttributes } from "react";

interface ImportMetaEnv {
  readonly VITE_API_URL?: string;
  readonly VITE_CWCLOUD_CONSOLE_URL?: string;
}

type ElementProps = DetailedHTMLProps<HTMLAttributes<HTMLElement>, HTMLElement> & Record<string, unknown>;

declare global {
  // The part of Stripe.js cwmerch uses (loaded at runtime from js.stripe.com).
  interface StripeElement {
    on(event: string, listener: (e: { error?: { message?: string } }) => void): void;
    mount(container: HTMLElement): void;
    destroy(): void;
  }
  interface StripeElements {
    create(type: string, options?: Record<string, unknown>): StripeElement;
  }
  interface Stripe {
    elements(options: Record<string, unknown>): StripeElements;
    confirmPayment(options: { elements: StripeElements; confirmParams: { return_url: string } }): Promise<{ error?: { message?: string } }>;
  }

  interface Window {
    // Stripe.js and gtag.js, loaded at runtime
    Stripe?: (publishableKey: string) => Stripe;
    dataLayer?: unknown[];
    [key: `ga-disable-${string}`]: boolean;
  }
}

declare module "react" {
  // iCloud Keychain / Safari's password generator reads it
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- React's own signature
  interface InputHTMLAttributes<T> {
    passwordrules?: string;
  }
  namespace JSX {
    interface IntrinsicElements {
      "img-slider": ElementProps;
      "video-player": ElementProps;
      "model-viewer": ElementProps;
    }
  }
}
