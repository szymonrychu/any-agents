import type { QueryClient } from '@tanstack/react-query'
import { createContext } from 'react'
import type { ConsoleApi } from './client'
import type { StreamController } from './stream'

export interface ConsoleContextValue {
  api: ConsoleApi
  controller: StreamController
  queryClient: QueryClient
}

export const ConsoleContext = createContext<ConsoleContextValue | null>(null)
