import { createGlobalStyle } from 'styled-components'

/**
 * Цвета темы. Кроме самих правил отдаёт их CSS-переменными (--bg, --surface, --text, --input, --border,
 * --hover), чтобы CSS-модули красились по теме без своих .dark/.light.
 */
const GlobalStyles = createGlobalStyle`
:root {
    --bg: ${({ theme }) => theme.body};
    --surface: ${({ theme }) => theme.playground};
    --text: ${({ theme }) => theme.text};
    --input: ${({ theme }) => theme.input};
    --border: ${({ theme }) => theme.border};
    --hover: ${({ theme }) => theme.hover};
    /* Старые имена, на которые давно ссылаются модули */
    --color-text-main: ${({ theme }) => theme.text};
    --playground: ${({ theme }) => theme.playground};
    --card: ${({ theme }) => theme.playground};
    color-scheme: ${({ theme }) => theme.scheme};
}
body {
    background: ${({ theme }) => theme.body};
    color: ${({ theme }) => theme.text};
    font-family: calibri;
}
.playground {
    background: ${({ theme }) => theme.playground};
}
.input {
    background: ${({ theme }) => theme.input};
    color: ${({ theme }) => theme.text};
}
`
export default GlobalStyles
