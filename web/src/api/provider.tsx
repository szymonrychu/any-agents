import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useEffect, useMemo, type ReactNode } from 'react'
import type { Backend } from './client'
import { ConsoleContext, type ConsoleContextValue } from './context'
import { isApiError } from './types'
import { StreamController } from './stream'

export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // events keep the cache current, so a refetch is for resync, reconnect and focus only
        staleTime: 30_000,
        retry: (count, error) => (isApiError(error) ? error.retryable && count < 2 : count < 1),
      },
      mutations: { retry: false },
    },
  })
}

export interface ConsoleProviderProps {
  backend: Backend
  queryClient?: QueryClient
  children: ReactNode
}

/** Gives hooks the API, the query client and the one event stream of the page. */
export function ConsoleProvider({ backend, queryClient, children }: ConsoleProviderProps) {
  const value = useMemo<ConsoleContextValue>(() => {
    const qc = queryClient ?? createQueryClient()
    return { api: backend.api, queryClient: qc, controller: new StreamController({ transport: backend.transport, queryClient: qc }) }
  }, [backend, queryClient])
  useEffect(() => {
    value.controller.start()
    return () => value.controller.stop()
  }, [value])
  return (
    <QueryClientProvider client={value.queryClient}>
      <ConsoleContext.Provider value={value}>{children}</ConsoleContext.Provider>
    </QueryClientProvider>
  )
}
