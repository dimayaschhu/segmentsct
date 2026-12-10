Feature: User segments

  # --- Creating segments ---

  Scenario Outline: Creating a segment with a missing field is rejected and stores nothing
    When I call method "CreateSegment" with request
      """
      <request>
      """
    Then I receive error "INVALID_ARGUMENT"
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive error "NOT_FOUND"

    Examples:
      | missing     | request                                               |
      | id          | {"name": "users in UA", "mongo_query": {"geo": "UA"}} |
      | name        | {"id": 1, "mongo_query": {"geo": "UA"}}               |
      | mongo_query | {"id": 1, "name": "users in UA"}                      |

  Scenario: Creating a segment with an existing id is rejected and keeps the first segment
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "first", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "second", "mongo_query": {"geo": "PL"}}
      """
    Then I receive error "ALREADY_EXISTS"

    # The segment still uses the query of the first one
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  # --- Reading segments ---

  Scenario: A new segment has no users until it is calculated
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """

  Scenario: A segment nobody matches is empty after recalculation
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """

  Scenario: Reading an unknown segment is not found
    When I call method "GetUsersInSegment" with request
      """
      {"id": 404}
      """
    Then I receive error "NOT_FOUND"

  # --- Who gets into a segment ---

  @smoke @yasd
  Scenario Outline: Only non-test users with the segment's geo get into the segment
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive response
      """
      {}
      """

    # The user gets a geo and a test flag
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "<geo>"}
      """
    And I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": <is_test>}
      """

    # Events are processed asynchronously, so give the consumer a moment
    And I wait 10 milliseconds
    When I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": <user_ids>}
      """

    Examples:
      | case                              | geo | is_test | user_ids |
      | regular user from the segment geo | UA  | false   | [101]    |
      | test user from the segment geo    | UA  | true    | []       |
      | regular user from another geo     | PL  | false   | []       |
      | test user from another geo        | PL  | true    | []       |

  Scenario: Results are sorted by user id
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 103, "geo": "UA"}
      """
    And I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I publish an event to "users.geo" with message
      """
      {"user_id": 102, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101, 102, 103]}
      """

  # --- Recalculation ---

  Scenario: New events do not change the result until the next recalculation
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """
    When I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  @smoke
  Scenario: A user who changes geo moves to the other segment after recalculation
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I call method "CreateSegment" with request
      """
      {"id": 2, "name": "users in PL", "mongo_query": {"geo": "PL"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 2}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 2}
      """
    Then I receive response
      """
      {"user_ids": []}
      """

    # The user moves to PL
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "PL"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 2}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 2}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: Recalculating twice without changes gives the same result
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: A segment with a broken query is skipped and does not stop the others
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "broken", "mongo_query": "this is not json"}
      """
    Then I receive response
      """
      {}
      """
    When I call method "CreateSegment" with request
      """
      {"id": 2, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    Then I receive response
      """
      {"updated": 1}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 2}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """
    When I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": []}
      """

  # --- Events ---

  Scenario: A test flag event does not erase the geo
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "test users in UA", "mongo_query": {"geo": "UA", "isTest": true}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": true}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: A geo event does not erase the test flag
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "test users in UA", "mongo_query": {"geo": "UA", "isTest": true}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": true}
      """
    And I wait 10 milliseconds
    And I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: The last event wins
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "regular users in UA", "mongo_query": {"geo": "UA", "isTest": false}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": true}
      """
    And I publish an event to "users.test_user" with message
      """
      {"user_id": 101, "is_test": false}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: Delivering the same event twice does not duplicate the user
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """

  Scenario: A bad event is ignored and the next valid event is processed
    When I call method "CreateSegment" with request
      """
      {"id": 1, "name": "users in UA", "mongo_query": {"geo": "UA"}}
      """
    Then I receive response
      """
      {}
      """
    When I publish an event to "users.geo" with message
      """
      {"user_id": -5, "geo": "UA"}
      """
    And I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 10 milliseconds
    And I call method "RunUpdateAllSegments" with request
      """
      {}
      """
    And I call method "GetUsersInSegment" with request
      """
      {"id": 1}
      """
    Then I receive response
      """
      {"user_ids": [101]}
      """
