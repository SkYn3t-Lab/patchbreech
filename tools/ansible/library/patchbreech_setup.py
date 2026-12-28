#!/usr/bin/python
# patchbreech - keeps a host's software up to date.
# Copyright (C) 2026 SkYn3t Lab
# SPDX-License-Identifier: LicenseRef-patchbreech

DOCUMENTATION = r"""
---
module: patchbreech_setup
short_description: Makes a patchbreech portal hold a setup
description:
  - Applies a setup document to a portal of patchbreech, as
    C(patchbreech api apply-setup) does. The document holds the portal's
    settings, roles, tags, scripts, held names, rules about software, package
    checks, programs from a publisher's releases, and jobs and policies.
  - A section that is not in the document is left alone. What a section that
    is does not name stays too, unless O(prune) is set.
  - The portal looks all of it over before it changes anything.
  - It asks the portal's API from the machine it runs on, so run it with
    C(delegate_to=localhost) or against localhost.
options:
  portal:
    description: The address of the portal, such as https://portal.example.
    type: str
    required: true
  api_key:
    description:
      - An API key of the portal, with what each section needs
        (docs/API.md, "The setup as a file").
      - Keep it in Ansible Vault. Give this or O(api_key_file).
    type: str
  api_key_file:
    description: A file on the machine the module runs on whose first line is the key.
    type: path
  setup:
    description: The document, in the form C(patchbreech api export-setup) gives.
    type: dict
    required: true
  prune:
    description: Delete what the document's sections do not name. Settings are never deleted.
    type: bool
    default: false
  ca_path:
    description: File of a certificate authority to trust for the portal.
    type: path
  timeout:
    description: How many seconds to wait for the portal.
    type: int
    default: 120
attributes:
  check_mode:
    support: full
  diff_mode:
    support: full
author:
  - SkYn3t Lab
"""

EXAMPLES = r"""
- name: The portal holds what is in the repository
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Apply the setup
      patchbreech_setup:
        portal: https://portal.example
        api_key: "{{ patchbreech_api_key }}"
        setup: "{{ lookup('file', 'fleet.json') | from_json }}"
"""

RETURN = r"""
changes:
  description: What was changed, or would be in check mode.
  returned: success
  type: list
  elements: dict
  sample: [{"section": "jobs", "name": "Security fixes, nightly", "did": "change", "fields": ["schedule"]}]
not_in_file:
  description: What the portal has in the document's sections and the document does not name.
  returned: success
  type: list
  elements: dict
"""

import json

from ansible.module_utils.basic import AnsibleModule
from ansible.module_utils.common.text.converters import to_text
from ansible.module_utils.urls import fetch_url


def main():
    module = AnsibleModule(
        argument_spec=dict(
            portal=dict(type="str", required=True),
            api_key=dict(type="str", no_log=True),
            api_key_file=dict(type="path", no_log=False),
            setup=dict(type="dict", required=True),
            prune=dict(type="bool", default=False),
            ca_path=dict(type="path"),
            timeout=dict(type="int", default=120),
        ),
        required_one_of=[("api_key", "api_key_file")],
        mutually_exclusive=[("api_key", "api_key_file")],
        supports_check_mode=True,
    )
    p = module.params
    if not p["portal"].startswith(("https://", "http://")):
        module.fail_json(msg="portal is an address such as https://portal.example")
    key = p["api_key"]
    if not key:
        try:
            with open(p["api_key_file"]) as f:
                key = f.readline().strip()
        except (IOError, OSError) as e:
            module.fail_json(msg="the file with the API key could not be read: %s" % e)
        if not key:
            module.fail_json(msg="the first line of the file with the API key is empty")
        module.no_log_values.add(key)

    url = "%s/api/v2/setup?dry_run=%s&prune=%s" % (
        p["portal"].rstrip("/"), "true" if module.check_mode else "false", "true" if p["prune"] else "false")
    # The key goes to the address that was given and nowhere it sends on to,
    # and a login of this machine for that name does not take its place.
    answer, info = fetch_url(
        module, url, data=json.dumps(p["setup"]), method="PUT", timeout=p["timeout"], ca_path=p["ca_path"],
        headers={"Authorization": "Bearer " + key, "Content-Type": "application/json"},
        unredirected_headers=["Authorization"], use_netrc=False)
    status = info["status"]
    body = to_text(answer.read() if answer and status == 200 else info.get("body", ""), errors="replace")
    try:
        said = json.loads(body)
    except ValueError:
        said = {}
    if status != 200:
        module.fail_json(msg="the portal refused the setup: %s" % (said.get("error") or info.get("msg")), status=status)
    if "changes" not in said:
        module.fail_json(msg="what answered is not a portal's API: check the address")

    changes = said["changes"]
    lines = ["%s %s: %s%s" % (c["did"], c["section"], c["name"], " (%s)" % ", ".join(c["fields"]) if c.get("fields") else "") for c in changes]
    result = dict(changed=bool(changes), changes=changes, not_in_file=said.get("not_in_file", []))
    if module._diff:
        result["diff"] = dict(prepared="".join(line + "\n" for line in lines))
    module.exit_json(**result)


if __name__ == "__main__":
    main()
