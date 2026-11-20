#!/usr/bin/env node
// Импорт сериалов из локальной папки в AniDale (только для локальной разработки).
//
// Каждая подпапка — один релиз, внутри файлы серий (mkv/mp4). Название берётся из имени папки
// до « - » или «[», метаданные (русское название, описание, жанры, франшиза, постер, рейтинг) —
// с Shikimori. Серия загружается как есть: сервер нарежет HLS со всеми озвучками и текстовыми
// субтитрами («Надписи» включаются сами при русской озвучке) и найдёт опенинг с эндингом.
// С --burn серия перекодируется здесь в H.264 с одной русской дорожкой и вшитыми надписями.
//
//   node loadtest/import-anime.mjs "C:\Users\me\Desktop\сериалы"
//
// Флаги:
//   --limit N            не больше N серий за запуск
//   --only "часть имени" только папки, в имени которых есть эта строка
//   --replace            заменить видео уже загруженных серий (каждую один раз)
//   --burn               перекодировать здесь и вшить надписи вместо загрузки исходника
//   --encoder h264_amf   кодировщик для --burn (по умолчанию libx264)
//   --no-signs           с --burn: не вшивать надписи
//   --dry-run            только показать, что будет сделано
//   --remove             удалить релизы, созданные этим скриптом
//
// Переменные: API_URL (по умолчанию http://localhost:5000), ANIDALE_TOKEN — refreshToken администратора
// (без неё берётся первый пользователь из loadtest/fixtures.json). Повторный запуск пропускает
// уже загруженные серии. Свою разметку можно задать файлом meta.json в папке релиза:
//   { "shikimoriId": 21881, "title": "…", "genres": ["…"], "franchise": "…", "status": "completed" }

import { spawn } from 'node:child_process'
import fs from 'node:fs'
import http from 'node:http'
import https from 'node:https'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const STATE_FILE = path.join(here, 'import-state.json')
const API = (process.env.API_URL || 'http://localhost:5000').replace(/\/$/, '')
const SHIKI = 'https://shikimori.io/api/graphql'
const UA = 'AniDale-local-import'
const VIDEO_EXT = new Set(['.mkv', '.mp4', '.webm', '.avi', '.m4v', '.mov'])

// ---------- аргументы ----------
const args = process.argv.slice(2)
const flag = (name) => args.includes(name)
const option = (name, fallback) => {
  const i = args.indexOf(name)
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback
}
const opts = {
  root: args.find((a, i) => !a.startsWith('--') && !['--limit', '--only', '--encoder'].includes(args[i - 1])),
  limit: Number(option('--limit', Infinity)),
  only: option('--only', '').toLowerCase(),
  encoder: option('--encoder', 'libx264'),
  signs: !flag('--no-signs'),
  dryRun: flag('--dry-run'),
  remove: flag('--remove'),
  burn: flag('--burn'),
  replace: flag('--replace'),
}

const state = fs.existsSync(STATE_FILE) ? JSON.parse(fs.readFileSync(STATE_FILE, 'utf8')) : { releases: {} }
const saveState = () => fs.writeFileSync(STATE_FILE, JSON.stringify(state, null, 2))

function token() {
  if (process.env.ANIDALE_TOKEN) return process.env.ANIDALE_TOKEN
  const tokenFile = path.join(here, '.anidale-token')
  if (fs.existsSync(tokenFile)) return fs.readFileSync(tokenFile, 'utf8').trim()
  const fixtures = path.join(here, 'fixtures.json')
  if (fs.existsSync(fixtures)) {
    const user = JSON.parse(fs.readFileSync(fixtures, 'utf8')).users?.[0]
    if (user?.token) return user.token
  }
  throw new Error('Нужен ANIDALE_TOKEN — refreshToken администратора')
}

// ---------- AniDale API ----------
function request(url, { method = 'GET', headers = {}, body } = {}) {
  const u = new URL(url)
  const lib = u.protocol === 'https:' ? https : http
  return new Promise((resolve, reject) => {
    const req = lib.request(u, { method, headers }, (res) => {
      if ([301, 302, 307, 308].includes(res.statusCode) && res.headers.location) {
        res.resume()
        return resolve(request(new URL(res.headers.location, u).href, { method, headers, body }))
      }
      const chunks = []
      res.on('data', (c) => chunks.push(c))
      res.on('end', () => resolve({ status: res.statusCode, body: Buffer.concat(chunks) }))
    })
    req.on('error', reject)
    if (body && typeof body.pipe === 'function') body.pipe(req)
    else req.end(body)
  })
}

const authHeaders = () => ({ Cookie: `refreshToken=${token()}` })

async function gql(query, variables = {}) {
  const res = await request(`${API}/graphql`, {
    method: 'POST',
    headers: { ...authHeaders(), 'Content-Type': 'application/json' },
    body: JSON.stringify({ query, variables }),
  })
  const json = JSON.parse(res.body.toString('utf8'))
  if (json.errors?.length) throw new Error(json.errors.map((e) => e.message).join('; '))
  return json.data
}

// GraphQL multipart (спецификация graphql-multipart-request) — для постера.
async function gqlUpload(query, variables, files) {
  const boundary = '----anidale' + Math.random().toString(16).slice(2)
  const map = {}
  const parts = []
  const push = (s) => parts.push(Buffer.isBuffer(s) ? s : Buffer.from(s, 'utf8'))
  Object.keys(files).forEach((key, i) => (map[i] = [key]))
  push(`--${boundary}\r\nContent-Disposition: form-data; name="operations"\r\n\r\n${JSON.stringify({ query, variables })}\r\n`)
  push(`--${boundary}\r\nContent-Disposition: form-data; name="map"\r\n\r\n${JSON.stringify(map)}\r\n`)
  Object.values(files).forEach((f, i) => {
    push(`--${boundary}\r\nContent-Disposition: form-data; name="${i}"; filename="${f.name}"\r\nContent-Type: ${f.type}\r\n\r\n`)
    push(f.data)
    push('\r\n')
  })
  push(`--${boundary}--\r\n`)
  const body = Buffer.concat(parts)
  const res = await request(`${API}/graphql`, {
    method: 'POST',
    headers: { ...authHeaders(), 'Content-Type': `multipart/form-data; boundary=${boundary}`, 'Content-Length': body.length },
    body,
  })
  const json = JSON.parse(res.body.toString('utf8'))
  if (json.errors?.length) throw new Error(json.errors.map((e) => e.message).join('; '))
  return json.data
}

async function uploadVideo(file, name) {
  const size = fs.statSync(file).size
  const res = await request(`${API}/uploads/anime/video`, {
    method: 'POST',
    headers: {
      ...authHeaders(),
      'Content-Type': 'application/octet-stream',
      'Content-Length': size,
      'X-File-Name': encodeURIComponent(name),
    },
    body: fs.createReadStream(file),
  })
  const json = JSON.parse(res.body.toString('utf8') || '{}')
  if (res.status !== 200) throw new Error(`загрузка: ${res.status} ${json.message || ''}`)
  return json
}

// ---------- Shikimori ----------
const SHIKI_FIELDS = `id name russian kind status rating season airedOn { year } franchise
  poster { originalUrl } genres { russian kind } description`

async function shikimori(query, variables) {
  for (let attempt = 0; ; attempt++) {
    const res = await request(SHIKI, {
      method: 'POST',
      headers: { 'User-Agent': UA, 'Content-Type': 'application/json' },
      body: JSON.stringify({ query, variables }),
    })
    // Shikimori ограничивает частоту запросов: ждём и пробуем снова
    if (res.status === 429 && attempt < 5) {
      await sleep(1500 * (attempt + 1))
      continue
    }
    const json = JSON.parse(res.body.toString('utf8'))
    if (json.errors?.length) throw new Error('Shikimori: ' + json.errors.map((e) => e.message).join('; '))
    await sleep(400)
    return json.data
  }
}

const norm = (s) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

async function findAnime(title, id) {
  if (id) {
    const data = await shikimori(`query($ids: String) { animes(ids: $ids, limit: 1) { ${SHIKI_FIELDS} } }`, { ids: String(id) })
    return data.animes[0]
  }
  const data = await shikimori(`query($s: String) { animes(search: $s, limit: 10) { ${SHIKI_FIELDS} } }`, { s: title })
  const list = data.animes
  return list.find((a) => norm(a.name) === norm(title)) || list[0]
}

// Описание Shikimori размечено BBCode: [b]…[/b], [character=1]Имя[/character] и т. п.
const cleanDescription = (s = '') =>
  s
    .replace(/\[(\w+)(=[^\]]*)?\]([^[]*)\[\/\1\]/g, '$3')
    .replace(/\[[^\]]*\]/g, '')
    .replace(/ {2,}/g, ' ')
    .replace(/ +([,.;:!?»)])/g, '$1')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()

const SEASONS = { winter: 'Зима', spring: 'Весна', summer: 'Лето', fall: 'Осень' }
const KINDS = { tv: 'ТВ', tv_special: 'ТВ', ona: 'ONA', ova: 'OVA', special: 'OVA', movie: 'Фильм', music: 'ONA', pv: 'ONA', cm: 'ONA' }
const RATINGS = { none: '0+', g: '0+', pg: '6+', pg_13: '12+', r: '16+', r_plus: '18+', rx: '18+' }
const STATUSES = { anons: 'announced', ongoing: 'ongoing', released: 'completed' }

// ---------- файлы ----------
function folderTitle(name) {
  return name.split(/ - |\[/)[0].replace(/[_.]+/g, ' ').trim() || name
}

function episodeNumber(file) {
  const bracket = file.match(/\[(\d{1,4})(?:v\d)?\]/)
  if (bracket) return Number(bracket[1])
  const all = [...path.parse(file).name.matchAll(/(?:^|[^\d])(\d{1,4})(?!\d)/g)].map((m) => Number(m[1]))
  return all.find((n) => n > 0 && n < 1900) ?? null
}

function run(cmd, cmdArgs, { cwd, capture = false } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, cmdArgs, { cwd, stdio: capture ? ['ignore', 'pipe', 'pipe'] : ['ignore', 'ignore', 'pipe'] })
    let out = ''
    let err = ''
    child.stdout?.on('data', (c) => (out += c))
    child.stderr.on('data', (c) => {
      err += c
      if (!capture) {
        const m = String(c).match(/time=(\S+).*speed=\s*(\S+)/)
        if (m && process.stdout.isTTY) process.stdout.write(`\r      кодирую ${m[1]} (${m[2]})   `)
      }
    })
    child.on('error', reject)
    child.on('close', (code) => (code === 0 ? resolve(out) : reject(new Error(`${cmd} ${code}: ${err.slice(-800)}`))))
  })
}

async function probe(file) {
  const out = await run('ffprobe', ['-v', 'error', '-show_entries', 'stream=index,codec_type:stream_tags=language,title', '-of', 'json', file], { capture: true })
  return JSON.parse(out).streams
}

// Перекодирование в то, что играет любой браузер: H.264 yuv420p, AAC стерео, faststart.
async function encode(source, work, encoder, burnSigns) {
  const streams = await probe(source)
  const audio = streams.filter((s) => s.codec_type === 'audio')
  const subs = streams.filter((s) => s.codec_type === 'subtitle')
  const rus = Math.max(0, audio.findIndex((s) => /^(rus|ru)$/i.test(s.tags?.language || '')))
  const signs = subs.findIndex((s) => /надпис|sign/i.test(s.tags?.title || ''))

  // Путь в фильтре subtitles требует хитрого экранирования; жёсткая ссылка с простым именем проще.
  fs.mkdirSync(work, { recursive: true })
  const link = path.join(work, 'src' + path.extname(source))
  fs.rmSync(link, { force: true })
  try {
    fs.linkSync(source, link)
  } catch {
    fs.symlinkSync(source, link)
  }
  const out = path.join(work, 'out.mp4')
  const filters = []
  if (burnSigns && signs >= 0) filters.push(`subtitles=${path.basename(link)}:si=${signs}`)
  filters.push('format=yuv420p')
  const quality =
    encoder === 'libx264'
      ? ['-preset', 'veryfast', '-crf', '20', '-profile:v', 'high']
      : encoder === 'h264_amf'
        ? ['-quality', 'balanced', '-rc', 'qvbr', '-qvbr_quality_level', '24']
        : ['-cq', '23']
  try {
    await run(
      'ffmpeg',
      [
        '-v', 'error', '-stats', '-y', '-i', path.basename(link),
        '-map', '0:v:0', '-map', `0:a:${rus}?`, '-sn', '-dn',
        '-vf', filters.join(','),
        '-c:v', encoder, ...quality, '-maxrate', '8M', '-bufsize', '16M',
        '-c:a', 'aac', '-b:a', '192k', '-ac', '2',
        '-movflags', '+faststart', 'out.mp4',
      ],
      { cwd: work },
    )
  } finally {
    fs.rmSync(link, { force: true })
    process.stdout.write('\r' + ' '.repeat(50) + '\r')
  }
  return { file: out, signs: burnSigns && signs >= 0 }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

// ---------- шаги ----------
async function collect(root) {
  const dirs = fs
    .readdirSync(root, { withFileTypes: true })
    .filter((d) => d.isDirectory() && (!opts.only || d.name.toLowerCase().includes(opts.only)))
    .map((d) => path.join(root, d.name))
  const series = []
  for (const dir of dirs) {
    const metaFile = path.join(dir, 'meta.json')
    const meta = fs.existsSync(metaFile) ? JSON.parse(fs.readFileSync(metaFile, 'utf8')) : {}
    const episodes = fs
      .readdirSync(dir)
      .filter((f) => VIDEO_EXT.has(path.extname(f).toLowerCase()))
      .map((f) => ({ file: path.join(dir, f), number: episodeNumber(f) }))
      .filter((e) => e.number)
      .sort((a, b) => a.number - b.number)
    if (!episodes.length) continue
    const title = meta.searchTitle || folderTitle(path.basename(dir))
    const anime = await findAnime(title, meta.shikimoriId).catch((e) => {
      console.warn(`  ! ${title}: ${e.message}`)
      return null
    })
    series.push({ dir, title, meta, anime, episodes })
  }
  // Франшиза: релизы с одним slug на Shikimori получают общее имя — русское название самого раннего.
  const bySlug = {}
  for (const s of series) if (s.anime?.franchise) (bySlug[s.anime.franchise] ||= []).push(s)
  for (const group of Object.values(bySlug)) {
    const first = [...group].sort((a, b) => (a.anime.airedOn?.year || 9999) - (b.anime.airedOn?.year || 9999))[0]
    const name = (first.anime.russian || first.anime.name).replace(/\s+(II|2|сезон.*)$/i, '')
    for (const s of group) s.franchise = name
  }
  return series
}

function releaseInput(s) {
  const a = s.anime || {}
  const [seasonKey, seasonYear] = (a.season || '').split('_')
  const year = s.meta.year || a.airedOn?.year || Number(seasonYear) || new Date().getFullYear()
  return {
    title: s.meta.title || a.russian || a.name || s.title,
    originalTitle: s.meta.originalTitle || a.name || s.title,
    description: s.meta.description || cleanDescription(a.description),
    year,
    season: s.meta.season || SEASONS[seasonKey] || 'Зима',
    type: s.meta.type || KINDS[a.kind] || 'ТВ',
    ageRating: s.meta.ageRating || RATINGS[a.rating] || '12+',
    status: s.meta.status || STATUSES[a.status] || 'completed',
    franchise: s.meta.franchise ?? s.franchise ?? '',
    isPublished: true,
    genres: s.meta.genres || (a.genres || []).map((g) => g.russian).filter(Boolean),
  }
}

async function ensureRelease(s) {
  const input = releaseInput(s)
  const known = state.releases[s.dir]
  if (known) {
    const found = await gql('query($id: Int!) { animeRelease(id: $id) { id } }', { id: known.id }).catch(() => null)
    if (found?.animeRelease) return known.id
  }
  const existing = (await gql('query($s: String) { adminAnimeReleases(search: $s, limit: 20) { id title } }', { s: input.title })).adminAnimeReleases.find(
    (r) => r.title === input.title,
  )
  if (existing) {
    state.releases[s.dir] = { id: existing.id, title: input.title, created: false }
    saveState()
    return existing.id
  }
  const files = {}
  const variables = { input: { ...input, poster: null } }
  const posterUrl = s.anime?.poster?.originalUrl
  if (posterUrl && !posterUrl.includes('missing')) {
    const res = await request(posterUrl, { headers: { 'User-Agent': UA } })
    if (res.status === 200) files['variables.input.poster'] = { name: 'poster.jpg', type: 'image/jpeg', data: res.body }
  }
  const mutation = 'mutation($input: AnimeReleaseInput!) { saveAnimeRelease(input: $input) { id title } }'
  const data = Object.keys(files).length ? await gqlUpload(mutation, variables, files) : await gql(mutation, { input })
  const id = data.saveAnimeRelease.id
  state.releases[s.dir] = { id, title: input.title, created: true }
  saveState()
  console.log(`  + релиз #${id} «${input.title}» [${input.genres.join(', ')}]`)
  return id
}

async function removeAll() {
  for (const [dir, r] of Object.entries(state.releases)) {
    if (!r.created) continue
    await gql('mutation($id: Int!) { deleteAnimeRelease(id: $id) }', { id: r.id }).catch((e) => console.warn(`  ! #${r.id}: ${e.message}`))
    console.log(`  - удалён #${r.id} «${r.title}»`)
    delete state.releases[dir]
  }
  saveState()
}

async function main() {
  if (opts.remove) return removeAll()
  if (!opts.root || !fs.existsSync(opts.root)) {
    console.error('Укажите папку с сериалами: node loadtest/import-anime.mjs "C:\\путь\\к\\сериалам"')
    process.exit(1)
  }
  console.log('Ищу метаданные на Shikimori…')
  const series = await collect(opts.root)
  for (const s of series) {
    const a = s.anime
    console.log(`• ${path.basename(s.dir)}\n    → ${a ? `${a.russian || a.name} (shikimori ${a.id})` : 'не найдено, будет по имени папки'}; серий: ${s.episodes.length}`)
  }
  if (opts.dryRun) {
    for (const s of series) console.log(JSON.stringify(releaseInput(s), null, 2).slice(0, 600))
    return
  }

  const work = path.join(os.tmpdir(), 'anidale-import')
  let done = 0
  for (const s of series) {
    if (done >= opts.limit) break
    console.log(`\n${releaseInput(s).title}`)
    const releaseId = await ensureRelease(s)
    const existing = new Map(
      (await gql('query($id: Int!) { adminAnimeEpisodes(releaseId: $id) { id number } }', { id: releaseId })).adminAnimeEpisodes.map((e) => [e.number, e.id]),
    )
    for (const ep of s.episodes) {
      if (done >= opts.limit) break
      const id = existing.get(ep.number)
      // Повторный запуск пропускает загруженные серии; --replace заменяет их видео (например, ради дорожек)
      if (id && !(opts.replace && !state.replaced?.[`${releaseId}:${ep.number}`])) continue
      const started = Date.now()
      console.log(`  серия ${ep.number}${id ? ' (замена)' : ''}: ${path.basename(ep.file)}`)
      let encoded
      try {
        // По умолчанию грузим исходник как есть: сервер сам нарежет HLS со всеми озвучками и субтитрами.
        // --burn — старый путь: перекодировать здесь и вшить надписи (одна русская дорожка)
        const size0 = fs.statSync(ep.file).size
        const upload = opts.burn || size0 > 2 * 2 ** 30 ? (encoded = await encode(ep.file, work, opts.encoder, opts.signs)).file : ep.file
        const size = fs.statSync(upload).size
        const video = await uploadVideo(upload, `${releaseInput(s).title} — ${ep.number}${path.extname(upload)}`)
        await gql('mutation($input: AnimeEpisodeInput!) { saveAnimeEpisode(input: $input) { id } }', {
          input: { ...(id ? { id } : {}), releaseId, number: ep.number, videoFile: video.file },
        })
        if (id) {
          state.replaced = { ...state.replaced, [`${releaseId}:${ep.number}`]: true }
          saveState()
        }
        const secs = Math.round((Date.now() - started) / 1000)
        console.log(`    готово: ${(size / 2 ** 20).toFixed(0)} МБ, ${secs} с${encoded?.signs ? ', надписи вшиты' : encoded ? '' : ', исходник со всеми дорожками'}`)
        done++
      } catch (e) {
        console.error(`    ! ${e.message}`)
      } finally {
        if (encoded) fs.rmSync(encoded.file, { force: true })
      }
    }
  }
  console.log(`\nЗагружено серий: ${done}. HLS сервер нарежет в фоне.`)
}

main().catch((e) => {
  console.error(e)
  process.exit(1)
})
