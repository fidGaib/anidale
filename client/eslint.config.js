import js from '@eslint/js'
import react from 'eslint-plugin-react'
import globals from 'globals'
import tseslint from 'typescript-eslint'

// Архитектура по слоям (Feature-Sliced Design): app → pages → widgets → features → entities → shared.
// Каждый слой импортирует только нижележащие.
const layers = ['app', 'pages', 'widgets', 'features', 'entities', 'shared']

const layerRules = layers.slice(1).map((layer, i) => {
  const upper = layers.slice(0, i + 1)
  return {
    files: [`src/${layer}/**`],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              group: upper.flatMap((u) => [`@/${u}`, `@/${u}/*`]),
              message: `Импорт из вышестоящего слоя (${upper.join(', ')}) нарушает архитектуру: перенесите общий код ниже.`,
            },
          ],
        },
      ],
    },
  }
})

export default tseslint.config(
  { ignores: ['dist/**', 'src/shared/graphql/gql/**'] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  react.configs.flat.recommended,
  react.configs.flat['jsx-runtime'],
  {
    files: ['src/**/*.{ts,tsx,js,jsx}'],
    languageOptions: {
      ecmaVersion: 'latest',
      sourceType: 'module',
      globals: globals.browser,
    },
    settings: { react: { version: 'detect' } },
    rules: {
      'react/prop-types': 'off',
    },
  },
  ...layerRules,
)
