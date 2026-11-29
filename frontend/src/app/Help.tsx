import { useEffect, useState } from 'react';
import { Button, Group, Stack, Text, Title } from '@mantine/core';
import { getVersion, openDocumentation } from '../bridge/desktop';
import { appstrings, formatText } from '../shared/text';

/**
 * Shows the version of the running build, the control that opens the documentation in
 * the default browser, and the help sections from the product copy. It reports a
 * failure to read the version or to open the documentation through `onFailure`.
 */
export function Help({ onFailure }: { onFailure: (failure: string) => void }) {
  const [version, setVersion] = useState('');
  useEffect(
    function loadVersion() {
      let mounted = true;
      getVersion()
        .then(function showVersion(buildVersion) {
          if (mounted) setVersion(buildVersion);
        })
        .catch(function reportVersionError(versionError: unknown) {
          if (mounted) onFailure(String(versionError));
        });
      return function stopLoading() {
        mounted = false;
      };
    },
    [onFailure],
  );

  async function learnMore() {
    try {
      await openDocumentation();
    } catch (openError) {
      onFailure(String(openError));
    }
  }

  return (
    <section className="help-panel">
      <Title order={1} mb="xs">
        {appstrings.helpTitle}
      </Title>
      <Group mb="xl" gap="md">
        {version && (
          <Text size="sm" c="dimmed">
            {formatText(appstrings.helpVersion, { version })}
          </Text>
        )}
        <Button
          variant="default"
          size="xs"
          onClick={function openLearnMore() {
            void learnMore();
          }}
        >
          {appstrings.learnMore}
        </Button>
      </Group>
      <Stack gap="xl">
        {appstrings.helpSections.map(function helpSection(section) {
          return (
            <div key={section.title}>
              <Title order={3} size="h4" mb="xs">
                {section.title}
              </Title>
              <Text size="sm" c="dimmed" lh={1.7}>
                {section.text}
              </Text>
            </div>
          );
        })}
      </Stack>
    </section>
  );
}
