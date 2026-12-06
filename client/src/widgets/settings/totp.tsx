import { useMutation, useQuery } from '@apollo/client'
import qrcode from 'qrcode-generator'
import { useEffect, useMemo, useState } from 'react'

import {
  TOTP_DISABLE,
  TOTP_ENABLE,
  TOTP_RECOVERY_CODES,
  TOTP_SETUP,
  TOTP_STATUS,
} from '@/shared/graphql/documents/auth'
import { Btn } from '@/shared/ui/btn'
import { FormError } from '@/shared/ui/notice'

import { useHasPassword } from './linked'
import { EditorActions, SettingRow } from './row'
import cl from './ui.module.css'

/** SVG QR-кода (otpauth://) как data-URL. */
export const qrDataUrl = (text: string) => {
  const qr = qrcode(0, 'M')
  qr.addData(text)
  qr.make()
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true }))
}

/** Строка «Двухфакторный вход» в разделе «Безопасность». */
export const TotpRow = () => {
  const { data, refetch } = useQuery(TOTP_STATUS, { fetchPolicy: 'cache-and-network' })
  const [mode, setMode] = useState<'enable' | 'disable' | 'codes' | null>(null)
  const [codes, setCodes] = useState<string[] | null>(null)
  const status = data?.totpStatus
  const close = () => {
    setMode(null)
    void refetch()
  }
  return (
    <SettingRow
      label='Двухфакторный вход'
      value={status?.enabled ? 'Включён' : 'Выключен'}
      hint={
        codes ? (
          <RecoveryCodes codes={codes} onClose={() => setCodes(null)} />
        ) : status?.enabled ? (
          <>
            Осталось кодов восстановления: {status.recoveryLeft}.{' '}
            <button type='button' className={cl.inlineLink} onClick={() => setMode('codes')}>
              Новые коды
            </button>
          </>
        ) : (
          'Кроме пароля при входе нужен код из приложения (Google Authenticator, Яндекс Ключ и т. п.).'
        )
      }
      open={mode !== null}
      editLabel={status?.enabled ? 'Выключить' : 'Включить'}
      onEdit={() => setMode(status?.enabled ? 'disable' : 'enable')}
    >
      {mode === 'enable' && (
        <EnableForm
          onCancel={close}
          onDone={(list) => {
            setCodes(list)
            close()
          }}
        />
      )}
      {mode === 'disable' && <DisableForm onCancel={close} onDone={close} />}
      {mode === 'codes' && (
        <NewCodesForm
          onCancel={close}
          onDone={(list) => {
            setCodes(list)
            close()
          }}
        />
      )}
    </SettingRow>
  )
}

const RecoveryCodes = ({ codes, onClose }: { codes: string[]; onClose: () => void }) => (
  <div className={cl.stack}>
    <b>Сохраните коды восстановления — они показываются один раз.</b>
    <span>Каждый код можно ввести вместо кода из приложения один раз, если телефон потерян.</span>
    <pre className={cl.codes}>{codes.join('\n')}</pre>
    <div>
      <Btn variant='secondary' onClick={() => void navigator.clipboard?.writeText(codes.join('\n')).catch(() => undefined)}>
        Скопировать
      </Btn>{' '}
      <Btn variant='ghost' onClick={onClose}>
        Я сохранил(а)
      </Btn>
    </div>
  </div>
)

const EnableForm = ({ onCancel, onDone }: { onCancel: () => void; onDone: (codes: string[]) => void }) => {
  const [setup, setupState] = useMutation(TOTP_SETUP)
  const [enable, enableState] = useMutation(TOTP_ENABLE)
  const [code, setCode] = useState('')
  // Новый секрет — при открытии формы
  useEffect(() => {
    void setup().catch(() => undefined)
  }, [setup])
  const data = setupState.data?.totpSetup
  const qr = useMemo(() => (data ? qrDataUrl(data.uri) : ''), [data])
  const save = async () => {
    try {
      const res = await enable({ variables: { code: code.trim() } })
      if (res.data?.totpEnable) onDone(res.data.totpEnable)
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }
  return (
    <div className={cl.stack}>
      <span>1. Отсканируйте QR-код в приложении-аутентификаторе (или откройте ссылку на телефоне).</span>
      {qr && <img className={cl.qr} src={qr} alt='QR-код для приложения-аутентификатора' />}
      {data && (
        <span className={cl.muted}>
          Ключ вручную: <code>{data.secret}</code> ·{' '}
          <a href={data.uri} className={cl.inlineLink}>
            открыть в приложении
          </a>
        </span>
      )}
      <label className={cl.labeled}>
        2. Введите код из приложения
        <input
          className={cl.control}
          inputMode='numeric'
          autoComplete='one-time-code'
          maxLength={6}
          value={code}
          onChange={(e) => setCode(e.target.value)}
        />
      </label>
      <FormError>{setupState.error?.message || enableState.error?.message}</FormError>
      <EditorActions
        onSave={save}
        onCancel={onCancel}
        saveLabel='Включить'
        disabled={!data || code.trim().length !== 6}
        loading={enableState.loading}
      />
    </div>
  )
}

const DisableForm = ({ onCancel, onDone }: { onCancel: () => void; onDone: () => void }) => {
  const { hasPassword } = useHasPassword()
  const [pass, setPass] = useState('')
  const [code, setCode] = useState('')
  const [disable, { loading, error }] = useMutation(TOTP_DISABLE)
  const save = async () => {
    try {
      await disable({ variables: { pass, code: code.trim() } })
      onDone()
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }
  return (
    <div className={cl.stack}>
      {hasPassword && (
        <label className={cl.labeled}>
          Пароль
          <input className={cl.control} type='password' value={pass} onChange={(e) => setPass(e.target.value)} />
        </label>
      )}
      <label className={cl.labeled}>
        Код из приложения или код восстановления
        <input className={cl.control} autoComplete='one-time-code' value={code} onChange={(e) => setCode(e.target.value)} />
      </label>
      <FormError>{error?.message}</FormError>
      <EditorActions onSave={save} onCancel={onCancel} saveLabel='Выключить' disabled={(hasPassword && !pass) || !code.trim()} loading={loading} />
    </div>
  )
}

const NewCodesForm = ({ onCancel, onDone }: { onCancel: () => void; onDone: (codes: string[]) => void }) => {
  const { hasPassword } = useHasPassword()
  const [pass, setPass] = useState('')
  const [regenerate, { loading, error }] = useMutation(TOTP_RECOVERY_CODES)
  const save = async () => {
    try {
      const res = await regenerate({ variables: { pass } })
      if (res.data?.totpRecoveryCodes) onDone(res.data.totpRecoveryCodes)
    } catch {
      // Текст ошибки — из состояния мутации
    }
  }
  return (
    <div className={cl.stack}>
      <span>Старые коды восстановления перестанут работать.</span>
      {hasPassword && (
        <label className={cl.labeled}>
          Пароль
          <input className={cl.control} type='password' value={pass} onChange={(e) => setPass(e.target.value)} />
        </label>
      )}
      <FormError>{error?.message}</FormError>
      <EditorActions onSave={save} onCancel={onCancel} saveLabel='Получить новые коды' disabled={hasPassword && !pass} loading={loading} />
    </div>
  )
}
