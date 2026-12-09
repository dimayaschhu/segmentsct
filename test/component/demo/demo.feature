@demo
Feature: Demo for the team

  Scenario: A published event is saved to the database
    When I publish an event to "users.geo" with message
      """
      {"user_id": 101, "geo": "UA"}
      """
    And I wait 300 milliseconds
    # Open MongoDB now and run: db.users.find({id: 101})
    # Expected document: {id: 101, geo: "UA", isTest: false}
    And I sleep for 60 seconds
