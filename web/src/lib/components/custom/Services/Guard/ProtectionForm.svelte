<script lang="ts">
	import { setGuardProtection } from '$lib/api/services/guard';
	import DurationField from '$lib/components/custom/Services/Guard/DurationField.svelte';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import {
		portsLabel,
		protectionDraft,
		protectionLabel,
		protectionProblems,
		protectionRequest,
		requestError,
		type ProtectionField
	} from '$lib/components/zen/Services/Guard/guard';
	import type { GuardProtection, GuardScope } from '$lib/types/services/guard';
	import { handleAPIError } from '$lib/utils/http';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		protection: GuardProtection;
		afterChange: () => void;
	}

	let { open = $bindable(), protection, afterChange }: Props = $props();

	const FIELD_LABELS: Record<ProtectionField, string> = {
		enabled: 'Enabled',
		maxFailures: 'Max failures',
		findTime: 'Window',
		banTime: 'Ban time',
		maxBanTime: 'Longest ban',
		scope: 'Blocks'
	};

	// svelte-ignore state_referenced_locally
	let draft = $state(protectionDraft(protection));
	let saving = $state(false);

	const scopeOptions = $derived([
		{ value: 'ports', label: portsLabel(protection.ports) },
		{ value: 'all', label: 'All Traffic from the Address' }
	]);

	async function save() {
		const problems = protectionProblems(draft);
		const field = (Object.keys(problems) as ProtectionField[]).find((key) => problems[key]);
		if (field) {
			toast.error(`${FIELD_LABELS[field]}: ${problems[field]}`, { position: 'bottom-center' });
			return;
		}

		saving = true;
		const response = await setGuardProtection(protection.name, protectionRequest(draft));
		saving = false;
		if (response.status !== 'success') {
			handleAPIError(response);
			toast.error(requestError(response, `Failed to update ${protectionLabel(protection.name)}`), {
				position: 'bottom-center'
			});
			return;
		}

		toast.success(`${protectionLabel(protection.name)} updated`, { position: 'bottom-center' });
		afterChange();
		open = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="w-[96%] md:max-w-xl"
		showCloseButton={true}
		showResetButton={true}
		onReset={() => (draft = protectionDraft(protection))}
		onClose={() => (open = false)}
	>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[mdi--shield-lock-outline]"
					size="h-5 w-5"
					gap="gap-2"
					title={`Edit ${protectionLabel(protection.name)} Protection`}
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="flex flex-col gap-4">
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<CustomValueInput
					label="Max Failures"
					placeholder="5"
					hint="Failures allowed within the window, 1–100."
					bind:value={draft.maxFailures}
					classes="space-y-1.5"
				/>
				<DurationField label="Window" bind:value={draft.findTime} />
				<DurationField label="Ban Time" bind:value={draft.banTime} />
				<SimpleSelect
					label="Blocks"
					options={scopeOptions}
					classes={{
						parent: 'min-w-0 space-y-1.5',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 items-center overflow-hidden px-3 py-1 text-left'
					}}
					bind:value={draft.scope}
					onChange={(scope) => (draft.scope = scope as GuardScope)}
				/>
				<DurationField
					label="Longest Ban"
					hint="Each new ban of the same address doubles, up to this."
					disabled={!draft.escalate}
					classes="sm:col-span-2"
					bind:value={draft.maxBanTime}
				/>
			</div>

			<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
				<CustomCheckbox label="Ban repeat offenders for longer" bind:checked={draft.escalate} />
				<CustomCheckbox label="Enabled" bind:checked={draft.enabled} />
			</div>
		</div>

		<Dialog.Footer class="pt-2">
			<Button size="sm" onclick={save} disabled={saving}>{saving ? 'Saving...' : 'Save'}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
