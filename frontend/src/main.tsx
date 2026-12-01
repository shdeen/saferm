import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { MantineProvider } from '@mantine/core';
import '@mantine/core/styles.css';
import '@fontsource-variable/source-sans-3';
import './styles/app.css';
import { App } from './app/App';
import { theme } from './app/theme';

/** Mounts the desktop interface with its theme and the system color scheme as the default. */
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <MantineProvider theme={theme} defaultColorScheme="auto">
      <App />
    </MantineProvider>
  </StrictMode>,
);
