import { Check, toggle } from "./ScheduleTimeFields";

const TargetList = ({ title, items, selected, onToggle, empty }) => (
	<fieldset>
		<legend className="text-sm font-medium text-secondary-700 dark:text-white mb-1">
			{title}
		</legend>
		<div className="max-h-40 overflow-y-auto rounded border border-secondary-300 dark:border-secondary-600 p-2 space-y-1.5">
			{items.length === 0 && (
				<p className="text-sm text-secondary-500 dark:text-secondary-400">
					{empty}
				</p>
			)}
			{items.map(({ id, name }) => (
				<Check
					key={id}
					label={name}
					checked={selected.includes(id)}
					onChange={() => onToggle(id)}
				/>
			))}
		</div>
	</fieldset>
);

/** Chooses host groups and hosts. onChange receives { groupIds } or { hostIds }. */
const TargetFields = ({ hosts, hostGroups, hostIds, groupIds, onChange }) => (
	<div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
		<TargetList
			title="Host groups"
			items={hostGroups.map((g) => ({ id: g.id, name: g.name }))}
			selected={groupIds}
			onToggle={(id) => onChange({ groupIds: toggle(groupIds, id) })}
			empty="No host groups yet"
		/>
		<TargetList
			title="Hosts"
			items={hosts.map((h) => ({
				id: h.id,
				name: h.friendly_name || h.hostname || h.id,
			}))}
			selected={hostIds}
			onToggle={(id) => onChange({ hostIds: toggle(hostIds, id) })}
			empty="No hosts yet"
		/>
	</div>
);

export default TargetFields;
