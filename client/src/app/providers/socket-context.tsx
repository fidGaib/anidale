import { createContext, useEffect, useState } from 'react'

import { SOCKET_URL } from '@/shared/config'
import { RealtimeSocket, realtimeUrl } from '@/shared/lib/realtime'

import { useRefreshStore } from './routes/model'

interface SocketContextType {
  socket: RealtimeSocket | null
  isConnected: boolean
}

export const SocketContext = createContext<SocketContextType>({
  socket: null,
  isConnected: false,
})

export const SocketProvider = ({ children }: { children: React.ReactNode }) => {
  const [isConnected, setIsConnected] = useState(false)
  const [socket, setSocket] = useState<RealtimeSocket | null>(null)
  // Личные события (сообщения) сервер привязывает к пользователю по кукам из рукопожатия,
  // поэтому при входе, выходе и смене пользователя соединение пересоздаётся
  const myId = useRefreshStore((state) => state.refreshData.id)

  useEffect(() => {
    // Обычный WebSocket на /ws: сервер узнаёт пользователя по куке входа при подключении
    const next = new RealtimeSocket(realtimeUrl(SOCKET_URL), setIsConnected)

    setSocket(next)

    // Очистка при размонтировании и при смене пользователя
    return () => {
      next.disconnect()
      setSocket(null)
      setIsConnected(false)
    }
  }, [myId])

  return <SocketContext.Provider value={{ socket, isConnected }}>{children}</SocketContext.Provider>
}
