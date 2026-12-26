import { type DependencyList, type Dispatch, type SetStateAction, useCallback, useEffect, useRef, useState } from "react";

export interface AsyncState<T> {
  data: T;
  loading: boolean;
  error: any;
  reload: () => Promise<T | undefined>;
  setData: Dispatch<SetStateAction<T>>;
}

// useAsync runs `fn` when `deps` change and exposes {data, loading, error, reload, setData}.
export function useAsync<T>(fn: () => Promise<T> | T, deps: DependencyList, initial?: null): AsyncState<T | null>;
export function useAsync<T>(fn: () => Promise<T> | T, deps: DependencyList, initial: T): AsyncState<T>;
export function useAsync<T>(fn: () => Promise<T> | T, deps: DependencyList, initial: T | null = null): AsyncState<T | null> {
  const [data, setData] = useState<T | null>(initial);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<any>(null);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const seq = useRef(0);

  const reload = useCallback(async () => {
    const id = ++seq.current;
    setLoading(true);
    setError(null);
    try {
      const result = await fnRef.current();
      if (id === seq.current) setData(result);
      return result;
    } catch (e) {
      if (id === seq.current) setError(e);
      return undefined;
    } finally {
      if (id === seq.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  return { data, loading, error, reload, setData };
}
