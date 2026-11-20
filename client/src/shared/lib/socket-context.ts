import { createContext } from 'react'

import type { RealtimeSocket } from './realtime'

interface SocketContextType {
  socket: RealtimeSocket | null
  isConnected: boolean
}

export const SocketContext = createContext<SocketContextType>({
  socket: null,
  isConnected: false,
})
