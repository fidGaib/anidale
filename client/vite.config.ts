import react from '@vitejs/plugin-react-swc'
import autoprefixer from 'autoprefixer'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'url'
import { defineConfig, type Plugin } from 'vite'

const GQL_ARTIFACTS = fileURLToPath(new URL('./src/shared/graphql/gql/', import.meta.url))

/**
 * Замена `graphql(\`...\`)` на сам AST документа, сгенерированный codegen.
 *
 * По умолчанию client-preset складывает все операции в одну карту в gql.ts — она
 * не tree-shakeable, и первая страница тянет документы всех разделов (~370 КБ).
 * Здесь мы берём из gql.ts имя нужного документа, а из graphql.ts — его AST и
 * вставляем прямо в модуль домена. В итоге каждый документ живёт в чанке своей
 * страницы, а общего «графового» чанка на все разделы больше нет.
 *
 * Плагин работает только на сборке: исходники остаются с `graphql(\`...\`)`,
 * поэтому `npm run codegen` продолжает их видеть и типы проверяет tsc.
 */
const graphqlDirectImports = (): Plugin => {
  let documents: Map<string, string> | null = null
  let asts: Map<string, string> | null = null
  return {
    name: 'anidale-graphql-direct-imports',
    apply: 'build',
    transform(code, id) {
      if (!id.replace(/\\/g, '/').includes('/shared/graphql/documents/')) return
      if (!documents || !asts) {
        documents = new Map()
        const gql = readFileSync(`${GQL_ARTIFACTS}gql.ts`, 'utf8')
        for (const match of gql.matchAll(/^\s*("(?:[^"\\]|\\.)*"): types\.([A-Za-z0-9_]+),$/gm)) {
          documents.set(JSON.parse(match[1]), match[2])
        }
        asts = new Map()
        const graphql = readFileSync(`${GQL_ARTIFACTS}graphql.ts`, 'utf8')
        for (const match of graphql.matchAll(
          /^export const ([A-Za-z0-9_]+) = (\{.*?\}) as unknown as DocumentNode<.*>;$/gm,
        )) {
          asts.set(match[1], match[2])
        }
      }
      let replaced = false
      const out = code.replace(
        /export const ([A-Za-z0-9_]+) = graphql\(`([\s\S]*?)`\)/g,
        (whole, local: string, source: string) => {
          const document = documents!.get(source)
          const ast = document ? asts!.get(document) : undefined
          if (!ast) return whole
          replaced = true
          return `export const ${local} = ${ast}`
        },
      )
      if (!replaced) return
      const unresolved = out.match(/export const [A-Za-z0-9_]+ = graphql\(/g)
      if (unresolved) {
        console.warn(`[graphql] не удалось подставить AST (${id}): ${unresolved.join(', ')}`)
      }
      // Плагин react-swc идёт раньше и мог переписать кавычки/точку с запятой,
      // поэтому строку импорта убираем устойчивым выражением.
      return out.replace(
        /^import\s*\{\s*graphql\s*\}\s*from\s*['"]\.\.\/gql\/gql['"];?\s*\r?\n/m,
        '',
      )
    },
  }
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react(), graphqlDirectImports()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  css: {
    postcss: {
      plugins: [autoprefixer()],
    },
  },
  server: {
    /**
     * В разработке файлы хранилища отдаёт API. Проксируем их, чтобы картинки
     * и видео открывались с того же origin: тогда VITE_STATIC_URL можно не задавать.
     */
    proxy: {
      '/storage': 'http://localhost:5000',
    },
  },
  build: {
    rollupOptions: {
      output: {
        // Вендоры меняются реже кода приложения — выносим их в отдельные
        // долгоживущие чанки, чтобы после деплоя кэш браузера оставался валидным.
        // Vite 8 (rolldown) принимает только функцию, не объект.
        manualChunks: (id: string) => {
          if (!id.includes('node_modules')) return
          if (/(^|[\\/])node_modules[\\/](react|react-dom|react-router|react-router-dom)[\\/]/.test(id))
            return 'react-vendor'
          if (id.includes('@apollo') || id.includes('apollo-upload-client')) return 'apollo-vendor'
          if (/node_modules[\\/]graphql[\\/]/.test(id)) return 'apollo-vendor'
          if (id.includes('styled-components')) return 'styled-vendor'
          // Тяжёлый zxcvbn нужен только на страницах с паролем: отдельный чанк
          // подгружается вместе с ними, а не на первом экране.
          if (id.includes('zxcvbn')) return 'password-vendor'
        },
      },
    },
  },
})
