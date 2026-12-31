# Original synthetic MIT Zilant Inline RBS v1 fixture.
# @rbs generic T
class Player < Entity
  # @rbs @name: String
  # @rbs (String name, ?Integer level) -> bool
  def initialize(name, level = 1)
    @name = name
  end

  # @rbs (Integer x) -> String
  def convert(x)
    x.to_s
  end

  #: Integer
  attr_reader :id

  attr_writer :raw
  include Enumerable #[String]
  extend Helpers
  alias_method :name_alias, :initialize
  private
  def hidden
  end
  public
  alias collect convert
  # @rbs self.@kind: Symbol
  # @rbs @@count: Integer
  def endless = 1
  class << self
    def build
    end
  end
  # @rbs class ClassMethods
  class_methods do
    def helper
    end
  end
  CONST = 1 #: Integer
  PlayerAlias = Player #: class-alias
end
