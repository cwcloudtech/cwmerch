import { useEffect, useSyncExternalStore } from "react";

// The product whose page is shown ({name, url}), for what lives in the layout
// (the WhatsApp button); null on every other page.
interface CurrentProduct {
  name: string;
  url: string;
}
let current: CurrentProduct | null = null;
const listeners = new Set<() => void>();

const publish = (value: CurrentProduct | null) => {
  current = value;
  listeners.forEach((notify) => notify());
};

const subscribe = (notify: () => void) => {
  listeners.add(notify);
  return () => {
    listeners.delete(notify);
  };
};

export const useCurrentProduct = () => useSyncExternalStore(subscribe, () => current, () => null);

// usePublishProduct is called by the product page; an empty name clears it.
export const usePublishProduct = (name: string | undefined, url: string) => {
  useEffect(() => {
    if (!name) return undefined;
    publish({ name, url });
    return () => publish(null);
  }, [name, url]);
};
