@record:shop/cart/add-items
Feature: shop/cart/add-items

  @case:adds-items
  Scenario: Adds items
    Given an empty cart
    When the shopper adds 2 items
    Then the cart holds 2 items

  @case:starts-from-pre-state
  Scenario: Starts from pre state
    Given the cart from the pre state
    When the shopper adds 1 item
    Then the cart holds 4 items

  @case:shows-total
  Scenario: Shows total
    Given an empty cart
    Then the cart total is 10 euros

  @case:applies-coupon
  Scenario: Applies coupon
    Given an empty cart
    When the shopper applies a coupon

  @case:adds-many
  Scenario Outline: Adds many
    Given an empty cart
    When the shopper adds <count> items
    Then the cart holds <count> items

    Examples: small amounts
      | count |
      | 1 |
      | 2 |

    Examples: negative amounts
      | count |
      | -1 |
