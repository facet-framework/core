---
# Replace every value below. `id` names one capability, in lower case, with
# segments separated by slashes. Use the same domain/capability as the
# taxonomy when the project has one.
schema: facet-spec/0.1
id: checkout/discount-codes
title: Discount codes
# draft while any open question remains; approved once the owner signs off;
# deprecated when the capability is being removed.
status: draft
# The person or team who decides what this capability should do.
owner: product-checkout
# Gherkin language of the blocks below, for example en or de.
language: en
---

# Discount codes

> **What FACET checks in this file:** only the `gherkin` blocks. Every
> scenario in them is pinned, compared with the records that reference it,
> and can run against the code. Everything else in this file is read by
> people and agents, and no tool notices when it changes.

## Purpose

<!-- Not checked. Two or three sentences: which problem this capability
solves and for whom. Link the discovery evidence and the decision record
instead of repeating them. -->

Returning customers redeem a code for a reduction on one order. The code
campaign is decided in the growth plan; see the linked decision record.

## Rules

<!-- Checked. Write every rule that must hold as a scenario. One behaviour
per scenario, one `@case:` tag per scenario, and at least one scenario for
what happens when it goes wrong. A rule written only as prose here has no
drift a tool can prove. -->

```gherkin
Rule: A valid code reduces one order

  @case:valid-code-reduces-total
  Scenario: A valid code reduces the order total
    Given a cart totalling 100.00 EUR
    And the code "WELCOME10" grants 10 percent off
    When the customer applies "WELCOME10"
    Then the order total is 90.00 EUR

  @case:code-applies-once-per-order
  Scenario: A second code on the same order is refused
    Given an order with the code "WELCOME10" applied
    When the customer applies "SPRING5"
    Then the order keeps "WELCOME10"
    And the customer is told that only one code applies per order

Rule: An unusable code changes nothing

  @case:expired-code-is-rejected
  Scenario: An expired code is rejected
    Given the code "SUMMER20" expired yesterday
    When the customer applies "SUMMER20"
    Then the order total is unchanged
    And the customer is told that the code has expired
```

## Rules that bind several capabilities

<!-- Not checked here. A rule such as "prices are shown with VAT" or
"personal data is deleted after 30 days" belongs in a FACET policy or in a
scenario of every capability it binds. Name it and link it. -->

- Prices include VAT: see the pricing policy.

## Not part of this capability

<!-- Not checked. What a reader might expect here and will not find. -->

- Codes for business customers on invoice.

## How we know it works

<!-- Not checked. The signal a user or the business sees. -->

- Share of orders with a code, and refunds caused by wrong reductions.

## Open questions

<!-- Not checked. Keep `status: draft` while this list is not empty. -->

- Does a code apply to the shipping cost?

## Links

- Discovery: <link to interviews, experiments or the opportunity tree>
- Decision record: <link to the ADR>
- Design: <link to the prototype or design file>
