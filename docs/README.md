# Patchhaven Documentation

Three books, one file each:

| File | Book |
| --- | --- |
| [admin-guide.md](admin-guide.md) | Day-to-day usage for admins and operators in the web UI |
| [operator-guide.md](operator-guide.md) | Install, configure, OIDC SSO, agent management, troubleshooting |
| [api-integrations-guide.md](api-integrations-guide.md) | Discord, gethomepage, Ansible, Proxmox auto-enrollment, REST APIs |

The books are read on GitHub, and the web UI links to chapters in them.

## Editing

- Put new images into `assets/` and reference them as `![alt](assets/your-image.png)`.
- A chapter that other places link to has an `<a id="..."></a>` line above its
  heading. Keep the id when you rename the chapter. Ids that contain `patchmon`
  come from the project this one is based on and stay as they are.
- Adding a chapter? Add it to the table of contents at the top of the book.
