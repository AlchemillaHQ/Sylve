<script lang="ts">
	import { setGuardSettings } from '$lib/api/services/guard';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import {
		neverBanEntries,
		rejectedEntry,
		requestError,
		settingsDraft,
		settingsProblems,
		settingsRequest
	} from '$lib/components/zen/Services/Guard/guard';
	import type { GuardSettings } from '$lib/types/services/guard';
	import { handleAPIError } from '$lib/utils/http';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		settings: GuardSettings;
		afterChange: () => void;
	}

	let { open = $bindable(), settings, afterChange }: Props = $props();

	const EXAMPLE = '192.0.2.0/24\n2001:db8::/48';

	// svelte-ignore state_referenced_locally
	let draft = $state(settingsDraft(settings));
	let saving = $state(false);

	async function save() {
		const problems = settingsProblems(draft);
		const problem =
			problems.neverBan || (problems.ipv6Prefix && `IPv6 prefix: ${problems.ipv6Prefix}`);
		if (problem) {
			toast.error(problem, { position: 'bottom-center' });
			return;
		}

		saving = true;
		const response = await setGuardSettings(settingsRequest(draft));
		saving = false;
		if (response.status !== 'success') {
			handleAPIError(response);
			toast.error(
				rejectedEntry(response, neverBanEntries(draft.neverBan)) ||
					requestError(response, 'Failed to update Guard settings'),
				{ position: 'bottom-center' }
			);
			return;
		}

		toast.success('Guard settings updated', { position: 'bottom-center' });
		afterChange();
		open = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="w-[96%] md:max-w-lg"
		showCloseButton={true}
		showResetButton={true}
		onReset={() => (draft = settingsDraft(settings))}
		onClose={() => (open = false)}
	>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[mdi--shield-check-outline]"
					size="h-5 w-5"
					gap="gap-2"
					title="Never Ban"
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="flex flex-col gap-4">
			<CustomValueInput
				label="Addresses and Networks"
				placeholder={EXAMPLE}
				type="textarea"
				textAreaClasses="min-h-32 font-mono text-sm"
				hint="One per line. Loopback, this node’s addresses, trusted proxies and cluster peers are never banned anyway."
				bind:value={draft.neverBan}
				classes="space-y-1.5"
			/>
			<CustomValueInput
				label="IPv6 Prefix"
				placeholder="64"
				hint="IPv6 failures and bans cover this size of network, 32–128."
				bind:value={draft.ipv6Prefix}
				classes="space-y-1.5"
			/>
		</div>

		<Dialog.Footer class="pt-2">
			<Button size="sm" onclick={save} disabled={saving}>{saving ? 'Saving...' : 'Save'}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
