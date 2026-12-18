<script lang="ts">
	import { createGuardBan } from '$lib/api/services/guard';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import {
		BAN_DURATIONS,
		banProblems,
		banRequest,
		protectionLabel,
		requestError,
		type BanDraft
	} from '$lib/components/zen/Services/Guard/guard';
	import type { GuardProtection, GuardProtectionName } from '$lib/types/services/guard';
	import { handleAPIError } from '$lib/utils/http';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		protections: GuardProtection[];
		afterChange: () => void;
	}

	let { open = $bindable(), protections, afterChange }: Props = $props();

	const protectionOptions = $derived(
		protections.map((protection) => ({
			value: protection.name,
			label: protectionLabel(protection.name)
		}))
	);
	const selectClasses = {
		parent: 'min-w-0 space-y-1.5',
		label: 'flex h-7 items-center whitespace-nowrap text-sm',
		trigger:
			'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 py-1 text-left'
	};

	function emptyForm(): BanDraft {
		return { protection: protections[0]?.name ?? 'sylve', address: '', duration: '3600' };
	}

	let form = $state<BanDraft>(emptyForm());
	let saving = $state(false);

	async function save() {
		const problem = banProblems(form).address;
		if (problem) {
			toast.error(problem === 'Required' ? 'Address is required' : problem, {
				position: 'bottom-center'
			});
			return;
		}

		saving = true;
		const response = await createGuardBan(banRequest(form));
		saving = false;
		if (response.status !== 'success') {
			handleAPIError(response);
			toast.error(requestError(response, 'Failed to ban the address'), {
				position: 'bottom-center'
			});
			return;
		}

		toast.success(`${form.address.trim()} banned`, { position: 'bottom-center' });
		afterChange();
		open = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="w-[96%] md:max-w-lg"
		showCloseButton={true}
		showResetButton={true}
		onReset={() => (form = emptyForm())}
		onClose={() => (open = false)}
	>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[mdi--shield-lock-outline]"
					size="h-5 w-5"
					gap="gap-2"
					title="Ban an Address"
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
			<CustomValueInput
				label="Address or Network"
				placeholder="203.0.113.5 or 203.0.113.0/24"
				bind:value={form.address}
				classes="space-y-1.5 sm:col-span-2"
			/>
			<SimpleSelect
				label="Protection"
				options={protectionOptions}
				classes={selectClasses}
				bind:value={form.protection}
				onChange={(value) => (form.protection = value as GuardProtectionName)}
			/>
			<SimpleSelect
				label="Duration"
				options={BAN_DURATIONS}
				classes={selectClasses}
				bind:value={form.duration}
				onChange={(value) => (form.duration = value)}
			/>
		</div>

		<Dialog.Footer class="pt-2">
			<Button size="sm" onclick={save} disabled={saving}>{saving ? 'Banning...' : 'Ban'}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
