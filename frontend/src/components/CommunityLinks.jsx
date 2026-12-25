/**
 * Shared project links component.
 * Fetches links from GET /api/v1/community/links and renders with icons.
 * Used in: Layout (sidebar "Links"), Login (footer), FirstTimeWizard (Get Help step).
 */

import { useQuery } from "@tanstack/react-query";
import { BookOpen, Bug, CreditCard, Github } from "lucide-react";
import { communityAPI } from "../utils/api";

const ICON_MAP = {
	github: Github,
	// Bug, not Github: this sits next to the source code link and the two were
	// indistinguishable when both rendered the same GitHub mark.
	github_issues: Bug,
	docs: BookOpen,
	billing: CreditCard,
};

/**
 * Hook to fetch the project links. Returns { links, isLoading }.
 */
export const useCommunityLinks = () => {
	const { data, isLoading } = useQuery({
		queryKey: ["communityLinks"],
		queryFn: () => communityAPI.getLinks(),
		staleTime: 5 * 60 * 1000, // 5 min cache
	});
	return { links: data?.links ?? [], isLoading };
};

const LinkList = ({ links, className = "", linkClassName }) => (
	<div className={`flex flex-wrap items-center gap-2 ${className}`}>
		{links.map((link) => {
			const IconComponent = ICON_MAP[link.id];
			return (
				<a
					key={link.id}
					href={link.url}
					target="_blank"
					rel="noopener noreferrer"
					className={`flex items-center justify-center gap-1.5 px-3 h-10 rounded-lg transition-colors border text-sm font-medium ${linkClassName}`}
				>
					{IconComponent && <IconComponent className="h-5 w-5 flex-shrink-0" />}
					{link.label}
				</a>
			);
		})}
	</div>
);

/**
 * Renders the project links for the wizard "Get Help" step.
 */
export const WizardCommunityLinks = () => {
	const { links, isLoading } = useCommunityLinks();

	if (isLoading) {
		return (
			<div className="flex justify-center py-8">
				<div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary-600" />
			</div>
		);
	}

	return (
		<LinkList
			links={links}
			className="justify-center"
			linkClassName="border-secondary-200 dark:border-secondary-600 bg-white/50 dark:bg-secondary-800/50 hover:bg-secondary-100 dark:hover:bg-secondary-700 text-secondary-700 dark:text-secondary-200 hover:text-secondary-900 dark:hover:text-white"
		/>
	);
};

/**
 * Renders the project links for the Login page footer, on a dark overlay.
 */
export const LoginCommunityLinks = () => {
	const { links } = useCommunityLinks();

	return (
		<LinkList
			links={links.filter((l) => l.id !== "billing")}
			linkClassName="bg-white/10 hover:bg-white/20 backdrop-blur-sm border-white/10 text-white"
		/>
	);
};
