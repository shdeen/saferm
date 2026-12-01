import { useEffect, useState } from 'react';
import { Button, Group, Stack, Text, Title } from '@mantine/core';
import { getVersion, openDocumentation } from '../bridge/desktop';
import { appstrings, formatText } from '../shared/text';

/**
 * Displays help topics, the running version, and a button to open the documentation. Reports
 * errors from the version lookup or from opening the documentation.
 */
export function Help({ onFailure }: { onFailure: (failure: string) => void }) {
  const [version, setVersion] = useState('');
  useEffect(
    /** Requests the running version and returns a cleanup function that ignores a late response. */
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

  /** Asks the desktop to open the documentation and reports an error if it fails. */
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
